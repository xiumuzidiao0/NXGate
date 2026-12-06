package tunnel

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"aimili-vpngate-go/pkg/config"
	"aimili-vpngate-go/pkg/nodes"
)

type mockPrimaryConnector struct {
	connectedNode *nodes.Node
	status        string
	connectCalls  int
}

func (m *mockPrimaryConnector) Connect(target *nodes.Node) error {
	m.connectCalls++
	m.connectedNode = target
	m.status = "connected"
	return nil
}

func (m *mockPrimaryConnector) ConnectWithMode(target *nodes.Node, mode string) error {
	m.connectCalls++
	m.connectedNode = target
	m.status = "connected"
	return nil
}

func (m *mockPrimaryConnector) GetActiveNode() *nodes.Node {
	return m.connectedNode
}

func (m *mockPrimaryConnector) GetStatus() string {
	return m.status
}

func TestUnlockFilterMatching(t *testing.T) {
	aiOnly := &nodes.UnlockResult{
		OpenAI:   nodes.StatusUnlocked,
		Claude:   nodes.StatusUnlocked,
		Gemini:   nodes.StatusUnlocked,
		Netflix:  nodes.StatusBlocked,
		Google:   nodes.StatusBlocked,
		IsProbed: true,
	}

	claudeBlocked := &nodes.UnlockResult{
		OpenAI:   nodes.StatusUnlocked,
		Claude:   nodes.StatusBlocked,
		Gemini:   nodes.StatusUnlocked,
		Netflix:  nodes.StatusBlocked,
		Google:   nodes.StatusBlocked,
		IsProbed: true,
	}

	streamOnly := &nodes.UnlockResult{
		OpenAI:   nodes.StatusBlocked,
		Claude:   nodes.StatusBlocked,
		Gemini:   nodes.StatusBlocked,
		Netflix:  nodes.StatusUnlocked,
		Google:   nodes.StatusUnlocked,
		IsProbed: true,
	}

	fullUnlock := &nodes.UnlockResult{
		OpenAI:   nodes.StatusUnlocked,
		Claude:   nodes.StatusUnlocked,
		Gemini:   nodes.StatusUnlocked,
		Netflix:  nodes.StatusUnlocked,
		Google:   nodes.StatusUnlocked,
		IsProbed: true,
	}

	// 1. None filter matches everything
	if !aiOnly.MatchFilter("none") || !streamOnly.MatchFilter("none") {
		t.Fatalf("none filter should match all")
	}

	// 2. AI filter (三大 AI 全部解锁)
	if !aiOnly.MatchFilter("ai") {
		t.Fatalf("aiOnly should match ai filter")
	}
	if claudeBlocked.MatchFilter("ai") {
		t.Fatalf("claudeBlocked should NOT match ai filter")
	}
	if streamOnly.MatchFilter("ai") {
		t.Fatalf("streamOnly should not match ai filter")
	}

	// 3. Streaming filter
	if !streamOnly.MatchFilter("streaming") {
		t.Fatalf("streamOnly should match streaming filter")
	}
	if aiOnly.MatchFilter("streaming") {
		t.Fatalf("aiOnly should not match streaming filter")
	}

	// 4. Full unlock filter
	if !fullUnlock.MatchFilter("full") {
		t.Fatalf("fullUnlock should match full filter")
	}
	if aiOnly.MatchFilter("full") || streamOnly.MatchFilter("full") || claudeBlocked.MatchFilter("full") {
		t.Fatalf("partial unlock should not match full filter")
	}
}

func TestSystemPrimaryGroupEvaluation(t *testing.T) {
	cfg := &config.Config{
		DataDir: t.TempDir(),
	}
	pool := NewPool(cfg, nil)
	np := nodes.NewNodePool(cfg)
	mgr := NewDynamicGroupManager(cfg, pool, np)

	mockPC := &mockPrimaryConnector{}
	mgr.SetPrimaryConnector(mockPC)
	ip, port := dynamicProbeFixture(t)

	// Inject candidate nodes
	np.SetCandidatesForTest([]*nodes.Node{
		{
			ID:           "node-us-ai",
			IP:           "1.1.1.1",
			CountryShort: "US",
			Score:        1000,
			Unlock: &nodes.UnlockResult{
				OpenAI: nodes.StatusUnlocked,
			},
		},
		{
			ID: "node-jp-stream",
			IP: ip, Port: port, Proto: "tcp",
			CountryShort: "JP",
			Score:        2000,
			Unlock: &nodes.UnlockResult{
				Netflix: nodes.StatusUnlocked,
			},
		},
	})

	sysGroup := mgr.GetGroup(SystemPrimaryGroupID)
	if sysGroup == nil || !sysGroup.IsSystem {
		t.Fatalf("expected system-primary group to exist and be system")
	}

	// Set criteria: Japan only
	sysGroup.Country = "JP"
	sysGroup.UnlockFilter = "streaming"
	_ = mgr.SaveGroup(sysGroup)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	mgr.EvaluateGroup(ctx, sysGroup)

	if mockPC.connectedNode == nil {
		t.Fatalf("expected primary connector to be called with JP streaming node")
	}
	if mockPC.connectedNode.ID != "node-jp-stream" {
		t.Fatalf("expected node-jp-stream, got %s", mockPC.connectedNode.ID)
	}
}

func TestFavoritesDynamicGroupEvaluation(t *testing.T) {
	cfg := &config.Config{
		DataDir: t.TempDir(),
	}
	pool := NewPool(cfg, nil)
	np := nodes.NewNodePool(cfg)
	mgr := NewDynamicGroupManager(cfg, pool, np)

	// Inject candidate nodes
	np.SetCandidatesForTest([]*nodes.Node{
		{
			ID:           "node-fast-unfavorite",
			IP:           "1.1.1.1",
			CountryShort: "JP",
			Score:        9999,
			LatencyMs:    10,
		},
		{
			ID:           "node-favorite-1",
			IP:           "2.2.2.2",
			CountryShort: "US",
			Score:        5000,
			LatencyMs:    50,
		},
	})

	// Add node-favorite-1 to favorites
	np.Favorites().Add("node-favorite-1")

	favGroup := &DynamicGroup{
		ID:              "dg-fav",
		Name:            "我的收藏组",
		Country:         "FAVORITES",
		TargetCount:     1,
		IntervalMinutes: 15,
		SortBy:          "latency",
	}
	_ = mgr.SaveGroup(favGroup)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	mgr.EvaluateGroup(ctx, favGroup)

	// Should only pick favorite node even if unfavorite has higher score / lower latency
	if favGroup.StatusText == "无匹配候选节点" || favGroup.StatusText == "无匹配收藏节点 (请在节点列表中添加收藏)" {
		t.Fatalf("expected to match favorite node, got %s", favGroup.StatusText)
	}
}

func TestCascadingFallbackAndConnectivityFilter(t *testing.T) {
	// 1. Test 204 / Connectivity Unlock filter
	probedGood := &nodes.UnlockResult{
		Google:           nodes.StatusUnlocked,
		Cloudflare:       nodes.StatusUnlocked,
		ThroughputPassed: true,
		IsProbed:         true,
	}
	if !probedGood.MatchFilter("204") || !probedGood.MatchFilter("connectivity") {
		t.Errorf("expected probedGood to pass 204 & connectivity filter")
	}

	probedDeadThroughput := &nodes.UnlockResult{
		Google:           nodes.StatusUnlocked,
		Cloudflare:       nodes.StatusUnlocked,
		ThroughputPassed: false,
		IsProbed:         true,
	}
	if probedDeadThroughput.MatchFilter("204") || probedDeadThroughput.MatchFilter("connectivity") {
		t.Errorf("expected dead throughput node to fail 204 & connectivity filter")
	}

	// 2. Test Dynamic Group Cascading Fallback
	cfg := &config.Config{
		DataDir: t.TempDir(),
	}

	np := nodes.NewNodePool(cfg)
	favNode := &nodes.Node{
		ID: "node-fav-us",
		IP: "127.0.0.1", Port: 1, Proto: "tcp",
		CountryShort: "US",
		Ping:         40,
		Score:        800,
	}
	jpNode := &nodes.Node{
		ID: "node-jp",
		IP: "127.0.0.1", Port: 1, Proto: "tcp",
		CountryShort: "JP",
		Ping:         60,
		Score:        600,
	}
	np.SetCandidatesForTest([]*nodes.Node{favNode, jpNode})
	np.Favorites().Add("node-fav-us")

	pool := NewPool(cfg, np)
	mgr := NewDynamicGroupManager(cfg, pool, np)

	// Group targeting KR with fallback to favorites
	fallbackGroup := &DynamicGroup{
		ID:              "dg-kr",
		Name:            "韩国出口组",
		Enabled:         true,
		Country:         "KR",
		TargetCount:     1,
		IntervalMinutes: 15,
		FallbackPolicy:  "favorites",
	}
	_ = mgr.SaveGroup(fallbackGroup)

	// Evaluate: KR has 0 nodes, should trigger fallback to favorites
	mgr.EvaluateGroup(context.Background(), fallbackGroup)

	g := mgr.GetGroup("dg-kr")
	if !g.InFallback {
		t.Fatalf("expected group to be in fallback mode when KR has 0 candidates")
	}
	if !strings.Contains(g.FallbackReason, "我的收藏组") {
		t.Errorf("expected fallback reason to mention 我的收藏组, got: %s", g.FallbackReason)
	}

	// Now add a healthy KR candidate -> evaluation should automatically failback to primary!
	krNode := &nodes.Node{
		ID: "node-kr",
		IP: "127.0.0.1", Port: 1, Proto: "tcp",
		CountryShort: "KR",
		Ping:         45,
		Score:        900,
	}
	np.SetCandidatesForTest([]*nodes.Node{favNode, jpNode, krNode})

	mgr.EvaluateGroup(context.Background(), fallbackGroup)

	gRecovered := mgr.GetGroup("dg-kr")
	if gRecovered.InFallback {
		t.Fatalf("expected group to recover and NOT be in fallback after KR node became available")
	}
	if gRecovered.FallbackReason != "" {
		t.Errorf("expected empty fallback reason after recovery, got: %s", gRecovered.FallbackReason)
	}
}

// ProbeNodes only needs a TCP accept for this connector-selection unit test.
func dynamicProbeFixture(t *testing.T) (string, int) {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, e := ln.Accept()
			if e != nil {
				return
			}
			c.Close()
		}
	}()
	host, ps, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(ps)
	return host, port
}

// TestSystemPrimaryGroupDoesNotInterruptInFlightConnect guards against the
// redundant reconnect burst: the health checker's failover and the 15s
// evaluation loop overlap, and without this guard the loop tears down a tunnel
// that is still being established to the very same relay.
func TestSystemPrimaryGroupDoesNotInterruptInFlightConnect(t *testing.T) {
	cfg := &config.Config{DataDir: t.TempDir()}
	pool := NewPool(cfg, nil)
	np := nodes.NewNodePool(cfg)
	mgr := NewDynamicGroupManager(cfg, pool, np)

	// Probe a local listener so the candidate probe cannot stall the evaluation.
	ip, port := dynamicProbeFixture(t)
	target := &nodes.Node{
		ID:           "node-jp-1",
		IP:           ip,
		Port:         port,
		Proto:        "tcp",
		CountryShort: "JP",
		Score:        1000,
	}
	np.SetCandidatesForTest([]*nodes.Node{target})

	// The connector reports "connecting" to this very node, i.e. a connect is in
	// flight right now.
	pc := &mockPrimaryConnector{connectedNode: target, status: "connecting"}
	mgr.SetPrimaryConnector(pc)

	sysGroup := mgr.GetGroup(SystemPrimaryGroupID)
	if sysGroup == nil {
		t.Fatal("expected system-primary group")
	}
	sysGroup.Country = "JP"
	sysGroup.IntervalMinutes = 30
	sysGroup.ConnectMode = "zero_tun"
	_ = mgr.SaveGroup(sysGroup)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	mgr.EvaluateGroup(ctx, sysGroup)

	if pc.connectCalls != 0 {
		t.Fatalf("expected the in-flight connect to be left alone, got %d new connect call(s)", pc.connectCalls)
	}
	if !strings.Contains(mgr.GetGroup(SystemPrimaryGroupID).StatusText, "建立中") {
		t.Fatalf("expected an \"establishing\" status, got %q", mgr.GetGroup(SystemPrimaryGroupID).StatusText)
	}
}

// TestSystemPrimaryGroupReconnectsWhenNotInFlight is the counterpart guard: when
// nothing is in flight the group must still drive the connection.
func TestSystemPrimaryGroupReconnectsWhenNotInFlight(t *testing.T) {
	cfg := &config.Config{DataDir: t.TempDir()}
	pool := NewPool(cfg, nil)
	np := nodes.NewNodePool(cfg)
	mgr := NewDynamicGroupManager(cfg, pool, np)

	// Probe a local listener so the candidate probe cannot stall the evaluation.
	ip, port := dynamicProbeFixture(t)
	target := &nodes.Node{
		ID:           "node-jp-2",
		IP:           ip,
		Port:         port,
		Proto:        "tcp",
		CountryShort: "JP",
		Score:        1000,
	}
	np.SetCandidatesForTest([]*nodes.Node{target})

	pc := &mockPrimaryConnector{status: "disconnected"}
	mgr.SetPrimaryConnector(pc)

	sysGroup := mgr.GetGroup(SystemPrimaryGroupID)
	sysGroup.Country = "JP"
	sysGroup.IntervalMinutes = 30
	sysGroup.ConnectMode = "zero_tun"
	_ = mgr.SaveGroup(sysGroup)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	mgr.EvaluateGroup(ctx, sysGroup)

	if pc.connectCalls == 0 {
		t.Fatal("expected the group to drive a connect when nothing is in flight")
	}
}

func TestProbeDialerConnectivityAndPrimaryExclusion(t *testing.T) {
	// 1. Failing dialer while context is still alive must return (false, nil)
	ok, err := probeDialerConnectivity(context.Background(), func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("connection refused")
	}, 200*time.Millisecond)
	if ok || err != nil {
		t.Fatalf("expected (false, nil) for dead dialer with active parent ctx, got (%v, %v)", ok, err)
	}

	// 2. Canceled parent context must report context error (unknown, not hard failure)
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	ok, err = probeDialerConnectivity(canceledCtx, func(context.Context, string, string) (net.Conn, error) {
		return nil, context.Canceled
	}, 200*time.Millisecond)
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("expected (false, context.Canceled), got (%v, %v)", ok, err)
	}

	// 3. Working dialer returns (true, nil)
	ln, lerr := net.Listen("tcp", "127.0.0.1:0")
	if lerr != nil {
		t.Fatal(lerr)
	}
	defer ln.Close()
	go func() {
		for {
			c, aerr := ln.Accept()
			if aerr != nil {
				return
			}
			_ = c.Close()
		}
	}()
	ok, err = probeDialerConnectivity(context.Background(), func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 500 * time.Millisecond}).DialContext(ctx, "tcp", ln.Addr().String())
	}, 500*time.Millisecond)
	if !ok || err != nil {
		t.Fatalf("expected (true, nil) for live dialer, got (%v, %v)", ok, err)
	}

	// 4. Secondary dynamic group must skip the primary connector's active node even in userland mode.
	cfg := &config.Config{DataDir: t.TempDir()}
	pool := NewPool(cfg, nil)
	np := nodes.NewNodePool(cfg)
	mgr := NewDynamicGroupManager(cfg, pool, np)

	ip, port := dynamicProbeFixture(t)
	primaryNode := &nodes.Node{
		ID:           "node-primary-sstp",
		IP:           ip,
		Port:         port,
		SSTPPort:     port,
		Proto:        "tcp",
		CountryShort: "US",
		LatencyMs:    10,
		Score:        1000,
	}
	np.SetCandidatesForTest([]*nodes.Node{primaryNode})
	mgr.SetPrimaryConnector(&mockPrimaryConnector{connectedNode: primaryNode, status: "connected"})

	secGroup := &DynamicGroup{
		ID:              "dg-us",
		Name:            "US Group",
		Enabled:         true,
		ConnectMode:     "zero_tun",
		Country:         "US",
		TargetCount:     1,
		IntervalMinutes: 15,
	}
	_ = mgr.SaveGroup(secGroup)

	ctx, evalCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer evalCancel()
	mgr.EvaluateGroup(ctx, secGroup)

	if np.Blacklist().IsNodeBlocked(primaryNode.ID, primaryNode.IP) {
		t.Fatal("secondary dynamic group should not dial or blacklist the active primary node")
	}
	if got := mgr.GetGroup("dg-us"); got != nil && len(got.ActiveTunnelIDs) != 0 {
		t.Fatalf("expected 0 tunnels started when only candidate is primary node, got %v", got.ActiveTunnelIDs)
	}

	// 5. Secondary dynamic group falls back to cold storage when target country is outside capped active pool.
	coldCfg := &config.Config{
		DataDir:             t.TempDir(),
		NodeHotPoolSize:     50,
		NodeStoreMaxSize:    500,
		NodeMinPerCountry:   0,
		NodeMajorCountryCap: 0,
	}
	coldTunnelPool := NewPool(coldCfg, nil)
	coldNodePool := nodes.NewNodePool(coldCfg)
	var batch []*nodes.Node
	for i := 1; i <= 55; i++ {
		batch = append(batch, &nodes.Node{
			ID:           "jp-fill-" + strconv.Itoa(i),
			IP:           "198.51.10." + strconv.Itoa(i),
			Port:         443,
			Proto:        "tcp",
			CountryShort: "JP",
			LatencyMs:    15,
			Score:        int64(10000 - i),
			FirstSeen:    time.Now(),
			LastSeen:     time.Now(),
		})
	}
	brIP, brPort := dynamicProbeFixture(t)
	coldBR := &nodes.Node{
		ID:           "cold-br-node",
		IP:           brIP,
		Port:         brPort,
		SSTPPort:     brPort,
		Proto:        "tcp",
		CountryShort: "BR",
		LatencyMs:    20,
		Score:        1,
		FirstSeen:    time.Now(),
		LastSeen:     time.Now(),
	}
	batch = append(batch, coldBR)
	coldNodePool.SetCandidatesForTest(batch)
	coldNodePool.RebuildCandidates()
	for _, n := range coldNodePool.GetCandidates() {
		if n.CountryShort == "BR" {
			t.Fatal("expected cold BR node to be excluded from 50-slot capped hot pool")
		}
	}

	coldMgr := NewDynamicGroupManager(coldCfg, coldTunnelPool, coldNodePool)
	brGroup := &DynamicGroup{
		ID:              "dg-br",
		Name:            "BR Group",
		Enabled:         true,
		ConnectMode:     "zero_tun",
		Country:         "BR",
		TargetCount:     1,
		IntervalMinutes: 15,
	}
	_ = coldMgr.SaveGroup(brGroup)
	evalCtx, evalBRCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer evalBRCancel()
	coldMgr.EvaluateGroup(evalCtx, brGroup)
	if got := coldMgr.GetGroup("dg-br"); got == nil || strings.Contains(got.StatusText, "无匹配候选节点") {
		t.Fatalf("expected cold-storage fallback to find BR candidate, got group=%+v", got)
	}
}

func TestEvictTunnelIDsAndBlockedPrimaryGuard(t *testing.T) {
	cfg := &config.Config{DataDir: t.TempDir()}
	np := nodes.NewNodePool(cfg)
	tp := NewPool(cfg, np)
	mgr := NewDynamicGroupManager(cfg, tp, np)

	sec := &DynamicGroup{
		ID:              "dg-evict",
		Name:            "Evict Group",
		Enabled:         true,
		Country:         "JP",
		TargetCount:     2,
		IntervalMinutes: 15,
		ActiveTunnelIDs: []string{"tun-1", "tun-2"},
	}
	if err := mgr.SaveGroup(sec); err != nil {
		t.Fatalf("save group: %v", err)
	}

	affected := mgr.EvictTunnelIDs([]string{"tun-1"})
	if len(affected) != 1 || affected[0] != "dg-evict" {
		t.Fatalf("expected [dg-evict] affected, got %v", affected)
	}
	updated := mgr.GetGroup("dg-evict")
	if len(updated.ActiveTunnelIDs) != 1 || updated.ActiveTunnelIDs[0] != "tun-2" {
		t.Fatalf("expected only tun-2 remaining, got %v", updated.ActiveTunnelIDs)
	}

	// Verify evaluatePrimarySystemGroup switches away when the current active node is blacklisted,
	// even with IntervalMinutes == 0 (fixed mode).
	blockedNode := &nodes.Node{ID: "n-bad", IP: "203.0.113.10", CountryShort: "JP", LatencyMs: 15, Score: 1000}
	cleanNode := &nodes.Node{ID: "n-good", IP: "203.0.113.20", CountryShort: "JP", LatencyMs: 25, Score: 900}
	np.SetCandidatesForTest([]*nodes.Node{blockedNode, cleanNode})
	np.Blacklist().MarkManual(blockedNode.ID, blockedNode.IP, blockedNode.CountryShort, "test block", time.Hour)

	mockPrimary := &mockPrimaryConnector{connectedNode: blockedNode, status: "connected"}
	mgr.SetPrimaryConnector(mockPrimary)

	sysGroup := mgr.GetGroup(SystemPrimaryGroupID)
	sysGroup.Enabled = true
	sysGroup.IntervalMinutes = 0
	if err := mgr.SaveGroup(sysGroup); err != nil {
		t.Fatalf("save sysGroup: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	mgr.evaluatePrimarySystemGroup(ctx, sysGroup, []*nodes.Node{cleanNode}, nil)
	if mockPrimary.connectCalls != 1 || mockPrimary.connectedNode == nil || mockPrimary.connectedNode.ID != "n-good" {
		t.Fatalf("expected fixed system-primary to switch from blacklisted node to n-good, calls=%d node=%+v", mockPrimary.connectCalls, mockPrimary.connectedNode)
	}
	if sysGroup.Diagnostics == nil || sysGroup.Diagnostics.Bottleneck != "connecting" || sysGroup.Diagnostics.Attempted != 1 {
		t.Fatalf("expected primary diagnostics connecting/attempted=1, got %+v", sysGroup.Diagnostics)
	}
}

func TestDynamicGroupDiagnosticsFunnel(t *testing.T) {
	cfg := &config.Config{DataDir: t.TempDir()}
	np := nodes.NewNodePool(cfg)
	tp := NewPool(cfg, np)
	mgr := NewDynamicGroupManager(cfg, tp, np)

	// 1. Empty pool -> pool_empty
	emptyGroup := &DynamicGroup{
		ID:          "dg-empty",
		Name:        "Empty Pool Test",
		Enabled:     true,
		Country:     "JP",
		TargetCount: 1,
	}
	if err := mgr.SaveGroup(emptyGroup); err != nil {
		t.Fatalf("save emptyGroup: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	mgr.EvaluateGroup(ctx, emptyGroup)
	gotEmpty := mgr.GetGroup("dg-empty")
	if gotEmpty == nil || gotEmpty.Diagnostics == nil || gotEmpty.Diagnostics.Bottleneck != "pool_empty" {
		t.Fatalf("expected pool_empty diagnostics, got %+v", gotEmpty)
	}

	// 2. Populate nodes across JP/US with different IP types & unlocks
	jpResNoAI := &nodes.Node{
		ID:            "n-jp-res",
		IP:            "198.51.100.11",
		Port:          443,
		Proto:         "udp",
		CountryShort:  "JP",
		IPType:        "residential",
		IsResidential: true,
		RiskScore:     10,
		RiskLevel:     nodes.RiskLevelPure,
		Unlock: &nodes.UnlockResult{
			IsProbed: true,
			OpenAI:   nodes.StatusBlocked,
			Claude:   nodes.StatusBlocked,
			Gemini:   nodes.StatusBlocked,
		},
	}
	usHostAI := &nodes.Node{
		ID:           "n-us-host",
		IP:           "198.51.100.22",
		Port:         443,
		Proto:        "udp",
		CountryShort: "US",
		IPType:       "hosting",
		IsHosting:    true,
		RiskScore:    60,
		RiskLevel:    nodes.RiskLevelHigh,
		Unlock: &nodes.UnlockResult{
			IsProbed: true,
			OpenAI:   nodes.StatusUnlocked,
			Claude:   nodes.StatusUnlocked,
			Gemini:   nodes.StatusUnlocked,
		},
	}
	np.SetCandidatesForTest([]*nodes.Node{jpResNoAI, usHostAI})

	// 2a. Country mismatch (DE) -> no_country_match
	_, diagCountry := mgr.filterCandidatesWithFunnel([]*nodes.Node{jpResNoAI, usHostAI}, "DE", "all", "any", "none")
	if diagCountry.TotalPool != 2 || diagCountry.AfterBlacklist != 2 || diagCountry.AfterCountry != 0 || diagCountry.Bottleneck != "no_country_match" {
		t.Fatalf("unexpected country funnel: %+v", diagCountry)
	}

	// 2b. Purity mismatch (US + pure_residential) -> no_ip_purity_match
	_, diagPurity := mgr.filterCandidatesWithFunnel([]*nodes.Node{jpResNoAI, usHostAI}, "US", "all", "pure_residential", "none")
	if diagPurity.AfterCountry != 1 || diagPurity.AfterIPType != 0 || diagPurity.Bottleneck != "no_ip_purity_match" {
		t.Fatalf("unexpected purity funnel: %+v", diagPurity)
	}

	// 2c. Unlock mismatch (JP + ai) -> EvaluateGroup persists diagnostics
	unlockGroup := &DynamicGroup{
		ID:           "dg-jp-ai",
		Name:         "JP AI",
		Enabled:      true,
		Country:      "JP",
		IPType:       "residential",
		PurityLevel:  "pure_residential",
		UnlockFilter: "ai",
		TargetCount:  2,
	}
	if err := mgr.SaveGroup(unlockGroup); err != nil {
		t.Fatalf("save unlockGroup: %v", err)
	}
	mgr.EvaluateGroup(ctx, unlockGroup)
	gotUnlock := mgr.GetGroup("dg-jp-ai")
	if gotUnlock == nil || gotUnlock.Diagnostics == nil {
		t.Fatalf("expected diagnostics on dg-jp-ai, got %+v", gotUnlock)
	}
	if gotUnlock.Diagnostics.TotalPool != 2 || gotUnlock.Diagnostics.AfterCountry != 1 || gotUnlock.Diagnostics.AfterIPType != 1 || gotUnlock.Diagnostics.AfterUnlock != 0 || gotUnlock.Diagnostics.Bottleneck != "no_unlock_match" {
		t.Fatalf("unexpected unlock funnel diagnostics: %+v", gotUnlock.Diagnostics)
	}

	// Mutating returned snapshot diagnostics must not corrupt stored state.
	gotUnlock.Diagnostics.Bottleneck = "mutated"
	if mgr.GetGroup("dg-jp-ai").Diagnostics.Bottleneck != "no_unlock_match" {
		t.Fatal("expected GetGroup to deep-copy Diagnostics")
	}

	// 2d. All matching candidates occupied by primary -> all_in_use
	busyGroup := &DynamicGroup{
		ID:          "dg-busy",
		Name:        "JP Busy",
		Enabled:     true,
		Country:     "JP",
		TargetCount: 1,
	}
	if err := mgr.SaveGroup(busyGroup); err != nil {
		t.Fatalf("save busyGroup: %v", err)
	}
	mgr.SetPrimaryConnector(&mockPrimaryConnector{connectedNode: jpResNoAI, status: "connected"})
	mgr.EvaluateGroup(ctx, busyGroup)
	gotBusy := mgr.GetGroup("dg-busy")
	if gotBusy == nil || gotBusy.Diagnostics == nil || gotBusy.Diagnostics.AfterUnlock != 1 || gotBusy.Diagnostics.AfterBusy != 0 || gotBusy.Diagnostics.Bottleneck != "all_in_use" {
		t.Fatalf("expected all_in_use diagnostics, got %+v", gotBusy)
	}

	// 2e. Blacklist everything -> all_blacklisted
	np.Blacklist().MarkManual(jpResNoAI.ID, jpResNoAI.IP, jpResNoAI.CountryShort, "test", time.Hour)
	np.Blacklist().MarkManual(usHostAI.ID, usHostAI.IP, usHostAI.CountryShort, "test", time.Hour)
	_, diagBL := mgr.filterCandidatesWithFunnel([]*nodes.Node{jpResNoAI, usHostAI}, "ALL", "all", "any", "none")
	if diagBL.AfterBlacklist != 0 || diagBL.Bottleneck != "all_blacklisted" {
		t.Fatalf("expected all_blacklisted funnel, got %+v", diagBL)
	}
}
