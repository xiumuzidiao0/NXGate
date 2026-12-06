package tunnel

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aimili-vpngate-go/pkg/config"
	"aimili-vpngate-go/pkg/nodes"
)

func TestTunnelListStableSorting(t *testing.T) {
	cfg := &config.Config{DataDir: t.TempDir()}
	pool := NewPool(cfg, nil)

	// Inject mock tunnels with out-of-order dev indices
	pool.mu.Lock()
	pool.tunnels["tun-3"] = &Tunnel{ID: "tun-3", DevName: "tun3", DevIndex: 3, Status: StatusConnected}
	pool.tunnels["tun-0"] = &Tunnel{ID: "tun-0", DevName: "tun0", DevIndex: 0, Status: StatusConnected}
	pool.tunnels["tun-2"] = &Tunnel{ID: "tun-2", DevName: "tun2", DevIndex: 2, Status: StatusConnected}
	pool.tunnels["tun-1"] = &Tunnel{ID: "tun-1", DevName: "tun1", DevIndex: 1, Status: StatusConnected}
	pool.mu.Unlock()

	tunnels := pool.ListTunnels()
	if len(tunnels) != 4 {
		t.Fatalf("expected 4 tunnels, got %d", len(tunnels))
	}

	for i, tun := range tunnels {
		expectedDev := fmt.Sprintf("tun%d", i)
		if tun.DevName != expectedDev || tun.DevIndex != i {
			t.Errorf("at index %d expected %s, got %s (devIdx: %d)", i, expectedDev, tun.DevName, tun.DevIndex)
		}
	}
}

func TestDevIndexRecyclingOnDeadTunnels(t *testing.T) {
	cfg := &config.Config{DataDir: t.TempDir()}
	pool := NewPool(cfg, nil)

	pool.mu.Lock()
	// Mark indices 0, 1, 2 as used by tunnels
	pool.usedDevs[0] = true
	pool.tunnels["tun-0"] = &Tunnel{ID: "tun-0", DevName: "tun0", DevIndex: 0, Status: StatusFailed}
	pool.usedDevs[1] = true
	pool.tunnels["tun-1"] = &Tunnel{ID: "tun-1", DevName: "tun1", DevIndex: 1, Status: StatusConnected}
	pool.usedDevs[2] = true
	pool.tunnels["tun-2"] = &Tunnel{ID: "tun-2", DevName: "tun2", DevIndex: 2, Status: StatusStopped}
	pool.mu.Unlock()

	// Cleanup dead tunnels 0 and 2, then alloc should reuse 2 (0 is reserved for primary).
	pool.ReapStaleTunnels()
	pool.mu.Lock()
	devIdx := pool.allocConcurrentDevIndexLocked()
	pool.mu.Unlock()

	if devIdx != 2 {
		t.Fatalf("expected reaped concurrent devIdx 2 to be reused, got %d", devIdx)
	}

	// Only active tunnel 1 should remain in pool
	pool.mu.RLock()
	if len(pool.tunnels) != 1 || pool.tunnels["tun-1"] == nil {
		t.Errorf("expected dead tunnels to be removed from pool map, got %d tunnels", len(pool.tunnels))
	}
	pool.mu.RUnlock()
}

func TestDynamicGroupFilteringDeadTunnels(t *testing.T) {
	cfg := &config.Config{DataDir: t.TempDir()}
	pool := NewPool(cfg, nil)
	np := nodes.NewNodePool(cfg)
	mgr := NewDynamicGroupManager(cfg, pool, np)

	// Save group with target count 3
	g := &DynamicGroup{
		ID:          "dg-test",
		Name:        "测试组",
		Enabled:     true,
		TargetCount: 3,
		Country:     "JP",
	}
	_ = mgr.SaveGroup(g)

	// Should have 2 groups: system-primary (TargetCount 1) and dg-test (TargetCount 3)
	groups := mgr.ListGroups()
	if len(groups) != 2 || groups[0].ID != SystemPrimaryGroupID || groups[1].TargetCount != 3 {
		t.Fatalf("expected 2 groups with system-primary first and dg-test targetCount 3, got %+v", groups)
	}
}

func TestPrimaryTunnelReservation(t *testing.T) {
	cfg := &config.Config{
		DataDir:        t.TempDir(),
		OpenVPNCommand: "true",
	}
	pool := NewPool(cfg, nil)

	// 1. Concurrent tunnel starts first
	node1 := &nodes.Node{ID: "node-1", IP: "1.1.1.1", CountryShort: "JP", ConfigData: "client\n"}
	tun1, err := pool.StartTunnel(node1)
	if err != nil {
		t.Fatalf("failed to start concurrent tunnel: %v", err)
	}

	// Concurrent tunnel MUST allocate tun1, NOT tun0!
	if tun1.DevIndex != 1 || tun1.DevName != "tun1" {
		t.Fatalf("expected concurrent tunnel to be tun1 (devIndex 1), got %s (devIndex %d)", tun1.DevName, tun1.DevIndex)
	}

	// 2. Primary tunnel starts second
	nodePrimary := &nodes.Node{ID: "node-primary", IP: "2.2.2.2", CountryShort: "US", ConfigData: "client\n"}
	tunPrimary, err := pool.StartPrimaryTunnel(nodePrimary)
	if err != nil {
		t.Fatalf("failed to start primary tunnel: %v", err)
	}

	// Primary tunnel MUST allocate tun0 (devIndex 0)!
	if tunPrimary.DevIndex != 0 || tunPrimary.DevName != "tun0" {
		t.Fatalf("expected primary tunnel to be tun0 (devIndex 0), got %s (devIndex %d)", tunPrimary.DevName, tunPrimary.DevIndex)
	}

	// Clean up
	_ = pool.StopTunnel(tun1.ID)
	_ = pool.StopTunnel(tunPrimary.ID)
}

func TestCleanupTunnelIsIdempotentAndReleasesDevice(t *testing.T) {
	cfg := &config.Config{DataDir: t.TempDir()}
	pool := NewPool(cfg, nil)
	tun := &Tunnel{
		ID:       "tun-cleanup",
		DevName:  "tun2",
		DevIndex: 2,
		Status:   StatusFailed,
		done:     make(chan struct{}),
	}

	pool.mu.Lock()
	pool.tunnels[tun.ID] = tun
	pool.usedDevs[tun.DevIndex] = true
	pool.mu.Unlock()

	pool.cleanupTunnel(tun, tun.ID)
	pool.cleanupTunnel(tun, tun.ID)

	select {
	case <-tun.done:
	default:
		t.Fatal("cleanup did not close the completion channel")
	}

	pool.mu.RLock()
	_, exists := pool.tunnels[tun.ID]
	used := pool.usedDevs[tun.DevIndex]
	pool.mu.RUnlock()
	if exists || used {
		t.Fatalf("cleanup did not release tunnel state: exists=%v used=%v", exists, used)
	}
}

func TestTunnelSnapshotCopiesUnlock(t *testing.T) {
	tun := &Tunnel{ID: "tun-unlock", Status: StatusConnected, IsUserland: true}
	result := &UnlockResult{OpenAI: StatusUnlocked, CheckedAt: time.Now()}
	tun.SetUnlock(result)

	snapshot := tun.Snapshot()
	if !snapshot.IsUserland {
		t.Fatal("snapshot did not copy IsUserland")
	}
	result.OpenAI = StatusBlocked
	if snapshot.Unlock == nil || snapshot.Unlock.OpenAI != StatusUnlocked {
		t.Fatal("snapshot retained a mutable unlock pointer")
	}
}

func TestStopTunnelWaitsForCleanup(t *testing.T) {
	cfg := &config.Config{DataDir: t.TempDir()}
	scriptPath := filepath.Join(t.TempDir(), "fake-openvpn.sh")
	if err := os.WriteFile(scriptPath, []byte("#!/bin/sh\nsleep 30\n"), 0700); err != nil {
		t.Fatalf("write fake openvpn: %v", err)
	}
	cfg.OpenVPNCommand = scriptPath

	pool := NewPool(cfg, nil)
	tun, err := pool.StartTunnel(&nodes.Node{
		ID:           "node-stop",
		IP:           "192.0.2.1",
		CountryShort: "JP",
		ConfigData:   "client\nremote 192.0.2.1 1194 udp\n",
	})
	if err != nil {
		t.Fatalf("StartTunnel failed: %v", err)
	}
	if err := pool.StopTunnel(tun.ID); err != nil {
		t.Fatalf("StopTunnel failed: %v", err)
	}

	pool.mu.RLock()
	_, exists := pool.tunnels[tun.ID]
	used := pool.usedDevs[tun.DevIndex]
	pool.mu.RUnlock()
	if exists || used {
		t.Fatalf("tunnel resources not released: exists=%v used=%v", exists, used)
	}

	select {
	case <-tun.done:
	default:
		t.Fatal("cleanup completion channel was not closed")
	}
}

func TestPrepareSafeOpenVPNConfig(t *testing.T) {
	dangerousConfig := `client
dev tun
proto udp
remote 198.51.100.1 1194
redirect-gateway def1
redirect-private def1
route-gateway 10.211.254.254
route 10.0.0.0 255.0.0.0
route-ipv6 ::/0
dhcp-option DNS 10.211.254.254
dhcp-option DOMAIN bad.local
block-outside-dns
register-dns
topology subnet
up /etc/openvpn/update-resolv-conf
down /etc/openvpn/update-resolv-conf
script-security 2
iproute /bin/ip
verb 4
auth-user-pass
<ca>
-----BEGIN CERTIFICATE-----
MIIB...
-----END CERTIFICATE-----
</ca>
`
	authPath := "/tmp/test_auth.txt"
	devName := "tun0"

	safe := prepareSafeOpenVPNConfig(dangerousConfig, authPath, devName)
	fullText := strings.Join(safe, "\n")

	// 1. Must NOT contain dangerous routing, gateway, DNS or script directives
	forbiddenPrefixes := []string{
		"redirect-gateway",
		"redirect-private",
		"route-gateway",
		"route ",
		"route-ipv6",
		"dhcp-option",
		"block-outside-dns",
		"register-dns",
		"topology",
		"up ",
		"down ",
		"script-security 2",
		"iproute",
	}
	for _, line := range safe {
		for _, f := range forbiddenPrefixes {
			if strings.HasPrefix(strings.ToLower(line), f) {
				t.Errorf("expected config lines to NOT start with forbidden directive %q, but line was: %s", f, line)
			}
		}
	}

	// 2. Must contain core isolation directives
	required := []string{
		"route-noexec",
		"route-nopull",
		"pull-filter ignore \"redirect-gateway\"",
		"pull-filter ignore \"redirect-private\"",
		"pull-filter ignore \"route-gateway\"",
		"pull-filter ignore \"route\"",
		"pull-filter ignore \"route-ipv6\"",
		"pull-filter ignore \"dhcp-option\"",
		"pull-filter ignore \"topology\"",
		"pull-filter ignore \"block-outside-dns\"",
		"pull-filter ignore \"register-dns\"",
		"pull-filter ignore \"ip-win32\"",
		"script-security 1",
		"dev tun0",
		"dev-type tun",
		"auth-user-pass " + authPath,
	}
	for _, r := range required {
		if !strings.Contains(fullText, r) {
			t.Errorf("expected config to contain required directive %q, but missing from:\n%s", r, fullText)
		}
	}

	// 3. Must preserve certificate blocks
	if !strings.Contains(fullText, "-----BEGIN CERTIFICATE-----") || !strings.Contains(fullText, "-----END CERTIFICATE-----") {
		t.Errorf("certificate block was corrupted")
	}
}

func TestDetectSSHPorts(t *testing.T) {
	ports := detectSSHPorts()
	if len(ports) == 0 {
		t.Fatalf("expected at least default port 22")
	}
	found22 := false
	for _, p := range ports {
		if p == 22 {
			found22 = true
			break
		}
	}
	if !found22 {
		t.Errorf("expected port 22 in detected ports: %v", ports)
	}

	// Test custom file parser
	tmpFile := filepath.Join(t.TempDir(), "sshd_config")
	_ = os.WriteFile(tmpFile, []byte("# SSH config\nPort 2222\nport 50022\n# Port 9999\n"), 0644)
	customPorts := map[int]bool{}
	parseSSHDConfigFile(tmpFile, customPorts)
	if !customPorts[2222] || !customPorts[50022] || customPorts[9999] {
		t.Errorf("failed to parse custom sshd ports: %+v", customPorts)
	}
}

type mockHealthCloser struct {
	healthy bool
	closed  bool
}

func (m *mockHealthCloser) Close() error {
	m.closed = true
	return nil
}

func (m *mockHealthCloser) IsHealthy() bool {
	return m.healthy
}

func TestUserlandTunnelHealthAndReap(t *testing.T) {
	cfg := &config.Config{DataDir: t.TempDir()}
	pool := NewPool(cfg, nil)

	hc := &mockHealthCloser{healthy: true}
	dummyDialer := func(context.Context, string, string) (net.Conn, error) {
		return nil, fmt.Errorf("unused")
	}

	tun := &Tunnel{
		ID:         "tun-userland-1",
		DevName:    "sstp1",
		DevIndex:   1,
		Status:     StatusConnected,
		IsUserland: true,
		Dialer:     dummyDialer,
		Closer:     hc,
		done:       make(chan struct{}),
	}

	pool.mu.Lock()
	pool.usedDevs[1] = true
	pool.tunnels[tun.ID] = tun
	pool.mu.Unlock()

	if !tun.IsHealthy() || !tun.IsAvailable() {
		t.Fatal("expected connected userland tunnel with healthy closer to be healthy and available")
	}

	// Simulate dead/black-holed SSTP session while status hasn't flipped yet.
	hc.healthy = false
	if tun.IsHealthy() || tun.IsAvailable() {
		t.Fatal("expected userland tunnel with unhealthy closer to report unhealthy and unavailable")
	}

	pool.ReapStaleTunnels()
	if !hc.closed {
		t.Fatal("expected ReapStaleTunnels to close unhealthy userland tunnel")
	}
	if pool.GetTunnel(tun.ID) != nil {
		t.Fatal("expected unhealthy userland tunnel to be removed from pool")
	}
	pool.mu.Lock()
	reusedIdx := pool.allocConcurrentDevIndexLocked()
	pool.mu.Unlock()
	if reusedIdx != 1 {
		t.Fatalf("expected devIndex 1 to be recycled after reaping unhealthy userland tunnel, got %d", reusedIdx)
	}
}

func TestRegisterPrimaryUserlandEntryLifecycleAndReap(t *testing.T) {
	cfg := &config.Config{DataDir: t.TempDir()}
	pool := NewPool(cfg, nil)
	np := nodes.NewNodePool(cfg)
	mgr := NewDynamicGroupManager(cfg, pool, np)

	if _, err := pool.RegisterPrimaryUserlandTunnel(nil, nil); err == nil {
		t.Fatal("expected error for nil node/tunnel")
	}

	hc := &mockHealthCloser{healthy: true}
	doneCh := make(chan struct{})
	node := &nodes.Node{ID: "node-u-primary", IP: "198.51.100.8", CountryShort: "JP", LatencyMs: 42}
	dummyDialer := func(context.Context, string, string) (net.Conn, error) {
		return nil, fmt.Errorf("unused")
	}

	tun, err := pool.registerPrimaryUserlandEntry(node, "sstp-443", "ready", dummyDialer, nil, hc, doneCh)
	if err != nil {
		t.Fatalf("registerPrimaryUserlandEntry failed: %v", err)
	}
	if tun.ID != PrimaryUserlandTunnelID || tun.DevIndex != 0 || !tun.IsUserland || !tun.IsHealthy() {
		t.Fatalf("unexpected primary userland tunnel: %+v", tun)
	}

	listed := pool.ListTunnels()
	if len(listed) != 1 || listed[0].ID != PrimaryUserlandTunnelID {
		t.Fatalf("expected primary userland tunnel in ListTunnels, got %+v", listed)
	}
	if healthy := pool.GetHealthyTunnels(nil); len(healthy) != 1 || healthy[0].ID != PrimaryUserlandTunnelID {
		t.Fatalf("expected primary userland tunnel in GetHealthyTunnels, got %+v", healthy)
	}
	if groupTuns := mgr.GetTunnelsForGroups([]string{SystemPrimaryGroupID}); len(groupTuns) != 1 || groupTuns[0].ID != PrimaryUserlandTunnelID {
		t.Fatalf("expected system-primary group to resolve primary userland tunnel, got %+v", groupTuns)
	}

	// Closing sessionDone transitions status and reaps the tunnel from pool.
	close(doneCh)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if pool.GetTunnel(PrimaryUserlandTunnelID) == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if pool.GetTunnel(PrimaryUserlandTunnelID) != nil {
		t.Fatal("expected primary userland tunnel to be reaped after sessionDone closes")
	}

	// Register a second time and verify StopTunnel closes closer and cleans up DevIndex 0.
	hc2 := &mockHealthCloser{healthy: true}
	doneCh2 := make(chan struct{})
	if _, err := pool.registerPrimaryUserlandEntry(node, "sstp-443", "ready", dummyDialer, nil, hc2, doneCh2); err != nil {
		t.Fatalf("second registerPrimaryUserlandEntry failed: %v", err)
	}
	if err := pool.StopTunnel(PrimaryUserlandTunnelID); err != nil {
		t.Fatalf("StopTunnel failed: %v", err)
	}
	if !hc2.closed {
		t.Fatal("expected StopTunnel to close underlying userland closer")
	}
	if pool.GetTunnel(PrimaryUserlandTunnelID) != nil {
		t.Fatal("expected primary userland tunnel to be removed after StopTunnel")
	}
}

func TestPrimaryTunnelLookupAndHealthBatchVerdict(t *testing.T) {
	cfg := &config.Config{DataDir: t.TempDir()}
	np := nodes.NewNodePool(cfg)
	pool := NewPool(cfg, np)
	mgr := NewDynamicGroupManager(cfg, pool, np)

	// Secondary and probe tunnels must not be returned by PrimaryTunnel().
	pool.mu.Lock()
	pool.tunnels["sec-1"] = &Tunnel{
		ID:       "sec-1",
		DevName:  "tun1",
		DevIndex: 1,
		Status:   StatusConnected,
	}
	pool.tunnels["probe-0"] = &Tunnel{
		ID:       "probe-0",
		DevName:  "tun9",
		DevIndex: 0,
		Status:   StatusConnected,
		IsProbe:  true,
	}
	pool.mu.Unlock()
	if pt := pool.PrimaryTunnel(); pt != nil {
		t.Fatalf("expected nil PrimaryTunnel when only secondary/probe tunnels exist, got %+v", pt)
	}

	// Register unified primary userland tunnel at DevIndex 0.
	hc := &mockHealthCloser{healthy: true}
	doneCh := make(chan struct{})
	node := &nodes.Node{ID: "node-p0", IP: "198.51.100.88", CountryShort: "JP", LatencyMs: 28}
	dummyDialer := func(context.Context, string, string) (net.Conn, error) {
		return nil, fmt.Errorf("unused")
	}
	tun, err := pool.registerPrimaryUserlandEntry(node, "sstp-443", "ready", dummyDialer, nil, hc, doneCh)
	if err != nil {
		t.Fatalf("registerPrimaryUserlandEntry: %v", err)
	}
	defer func() {
		_ = pool.StopTunnel(PrimaryUserlandTunnelID)
		close(doneCh)
		<-tun.done
	}()
	if pt := pool.PrimaryTunnel(); pt == nil || pt.ID != PrimaryUserlandTunnelID {
		t.Fatalf("expected PrimaryTunnel to return %s, got %+v", PrimaryUserlandTunnelID, pt)
	}

	sysGroup := mgr.GetGroup(SystemPrimaryGroupID)
	if !mgr.isPrimaryGroupHealthy(sysGroup, map[*Tunnel]bool{tun: true}) {
		t.Fatal("expected primary group healthy when primary tunnel is healthy and healthBatch allows it")
	}
	// If healthBatch detected an egress blackhole on the primary tunnel, primary group must be marked unhealthy.
	if mgr.isPrimaryGroupHealthy(sysGroup, map[*Tunnel]bool{tun: false}) {
		t.Fatal("expected primary group unhealthy when healthBatch rejects primary tunnel")
	}
	// If the underlying userland session turns unhealthy, primary group must also report unhealthy.
	hc.healthy = false
	if mgr.isPrimaryGroupHealthy(sysGroup, nil) {
		t.Fatal("expected primary group unhealthy when underlying userland closer reports unhealthy")
	}
}
