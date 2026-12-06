package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"aimili-vpngate-go/pkg/config"
	"aimili-vpngate-go/pkg/nodes"
	"aimili-vpngate-go/pkg/proxy"
	"aimili-vpngate-go/pkg/tunnel"
	"aimili-vpngate-go/pkg/vpn"
)

func assertJSONKeys(t *testing.T, label string, m map[string]any, keys ...string) {
	t.Helper()
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			t.Errorf("%s missing required contract JSON key %q (got keys: %v)", label, k, m)
		}
	}
}

// TestCrossSurfaceAPIContracts guards the JSON schema shared by the Go backend,
// WebUI (web/src/**), and Android parsers (ApiParsers.kt) against silent field drift.
func TestCrossSurfaceAPIContracts(t *testing.T) {
	cfg := &config.Config{
		DataDir:   t.TempDir(),
		UIPath:    "testadmin",
		UIPort:    8787,
		ProxyPort: 7928,
	}
	np := nodes.NewNodePool(cfg)
	tp := tunnel.NewPool(cfg, np)
	vpnMgr := vpn.NewManager(cfg, np, tp)
	dm := tunnel.NewDynamicGroupManager(cfg, tp, np)
	pm := proxy.NewMultiPortManager(cfg, tp, dm)
	srv := NewServer(cfg, np, vpnMgr, tp, dm, pm, nil)

	n := &nodes.Node{
		ID:            "198.51.100.42:443",
		IP:            "198.51.100.42",
		Port:          443,
		Proto:         "tcp",
		CountryShort:  "JP",
		CountryLong:   "Japan",
		IPType:        "residential",
		IsResidential: true,
		RiskScore:     12,
		RiskLevel:     nodes.RiskLevelPure,
		LatencyMs:     38,
		Unlock: &nodes.UnlockResult{
			IsProbed:              true,
			OpenAI:                nodes.StatusBlocked,
			Claude:                nodes.StatusBlocked,
			Gemini:                nodes.StatusBlocked,
			Netflix:               nodes.StatusUnlocked,
			ThroughputPassed:      true,
			ThroughputBytesPerSec: 1250000,
		},
	}
	np.SetCandidatesForTest([]*nodes.Node{n})
	np.Favorites().Toggle(n.ID)
	vpnMgr.SetActiveNodeForTest(n)

	// 1. /api/status contract
	statusBytes, err := json.Marshal(srv.buildStatusResponse())
	if err != nil {
		t.Fatalf("marshal status: %v", err)
	}
	var statusObj map[string]any
	if err := json.Unmarshal(statusBytes, &statusObj); err != nil {
		t.Fatalf("unmarshal status: %v", err)
	}
	assertJSONKeys(t, "/api/status", statusObj,
		"vpn", "node_count", "stored_available_count", "hot_pool_limit", "major_country_cap",
	)
	vpnObj, ok := statusObj["vpn"].(map[string]any)
	if !ok {
		t.Fatalf("expected vpn object in /api/status")
	}
	assertJSONKeys(t, "/api/status.vpn", vpnObj, "status", "active_node_id", "active_node", "driver_mode", "zero_tun")
	activeNodeObj, ok := vpnObj["active_node"].(map[string]any)
	if !ok || activeNodeObj["is_favorite"] != true {
		t.Fatalf("expected active_node.is_favorite=true, got %+v", vpnObj["active_node"])
	}

	// 2. /api/tunnel-groups contract (including diagnostics funnel)
	dg := &tunnel.DynamicGroup{
		ID:           "dg-contract",
		Name:         "JP AI Contract",
		Enabled:      true,
		Country:      "JP",
		IPType:       "residential",
		PurityLevel:  "pure_residential",
		UnlockFilter: "ai",
		SortBy:       "latency",
		TargetCount:  2,
	}
	if err := dm.SaveGroup(dg); err != nil {
		t.Fatalf("save group: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	dm.EvaluateGroup(ctx, dg)

	wGroups := httptest.NewRecorder()
	srv.handleListTunnelGroups(wGroups, httptest.NewRequest(http.MethodGet, "/api/tunnel-groups", nil))
	if wGroups.Code != http.StatusOK {
		t.Fatalf("expected 200 for /api/tunnel-groups, got %d", wGroups.Code)
	}
	var groups []map[string]any
	if err := json.Unmarshal(wGroups.Body.Bytes(), &groups); err != nil {
		t.Fatalf("unmarshal groups: %v", err)
	}
	var contractGroup map[string]any
	for _, g := range groups {
		if g["id"] == "dg-contract" {
			contractGroup = g
			break
		}
	}
	if contractGroup == nil {
		t.Fatalf("missing dg-contract in /api/tunnel-groups response")
	}
	assertJSONKeys(t, "/api/tunnel-groups[]", contractGroup,
		"id", "name", "enabled", "is_system", "country", "ip_type", "purity_level",
		"unlock_filter", "sort_by", "target_count", "interval_minutes", "active_tunnel_ids",
		"status_text", "diagnostics",
	)
	diagObj, ok := contractGroup["diagnostics"].(map[string]any)
	if !ok {
		t.Fatalf("expected diagnostics object on dg-contract, got %#v", contractGroup["diagnostics"])
	}
	assertJSONKeys(t, "/api/tunnel-groups[].diagnostics", diagObj,
		"total_pool", "after_blacklist", "after_country", "after_ip_type",
		"after_unlock", "after_busy", "attempted", "dial_failed", "bottleneck",
	)
	if diagObj["bottleneck"] != "no_unlock_match" {
		t.Fatalf("expected bottleneck=no_unlock_match, got %v", diagObj["bottleneck"])
	}

	// 3. Tunnel snapshot contract (matches Android ApiParsers.parseTunnelItem)
	tunSnap := (&tunnel.Tunnel{
		ID:         "sstp-1",
		DevName:    "sstp1",
		DevIndex:   1,
		Node:       n,
		Status:     tunnel.StatusConnected,
		LatencyMs:  42,
		IsUserland: true,
		Unlock:     n.Unlock,
	}).Snapshot()
	tunSnap.Node.IsFavorite = true
	tunBytes, err := json.Marshal(tunSnap)
	if err != nil {
		t.Fatalf("marshal tunnel snapshot: %v", err)
	}
	var tunObj map[string]any
	if err := json.Unmarshal(tunBytes, &tunObj); err != nil {
		t.Fatalf("unmarshal tunnel snapshot: %v", err)
	}
	assertJSONKeys(t, "/api/tunnels[]", tunObj,
		"id", "dev_name", "dev_index", "status", "latency_ms", "is_userland", "node", "unlock",
	)
	unlockObj, ok := tunObj["unlock"].(map[string]any)
	if !ok {
		t.Fatalf("expected unlock object on tunnel snapshot")
	}
	assertJSONKeys(t, "/api/tunnels[].unlock", unlockObj,
		"is_probed", "openai", "claude", "gemini", "netflix", "throughput_passed", "throughput_bytes_per_sec",
	)

	// 4. Deep probe job contract (matches Android ApiParsers.parseDeepProbeJob)
	job := &NodeDeepProbeJob{
		JobID:     "probe-contract",
		Status:    "completed",
		Total:     1,
		Completed: 1,
		StartedAt: time.Now(),
		Results: []*tunnel.NodeDeepProbeResult{
			{
				NodeID:          n.ID,
				IP:              n.IP,
				Port:            n.Port,
				Proto:           n.Proto,
				CountryShort:    n.CountryShort,
				Status:          "ok",
				Driver:          "sstp",
				TCPReachable:    true,
				TCPLatencyMs:    28,
				TunnelConnected: true,
				EgressReachable: true,
				EgressLatencyMs: 95,
				SSTPPort:        443,
				Unlock:          n.Unlock,
			},
		},
	}
	jobBytes, err := json.Marshal(cloneDeepProbeJob(job))
	if err != nil {
		t.Fatalf("marshal deep probe job: %v", err)
	}
	var jobObj map[string]any
	if err := json.Unmarshal(jobBytes, &jobObj); err != nil {
		t.Fatalf("unmarshal deep probe job: %v", err)
	}
	assertJSONKeys(t, "/api/nodes/probe/deep", jobObj, "job_id", "status", "total", "completed", "results")
	resultsArr, ok := jobObj["results"].([]any)
	if !ok || len(resultsArr) != 1 {
		t.Fatalf("expected 1 result in deep probe job, got %#v", jobObj["results"])
	}
	resObj, ok := resultsArr[0].(map[string]any)
	if !ok {
		t.Fatalf("expected map result object")
	}
	assertJSONKeys(t, "/api/nodes/probe/deep.results[]", resObj,
		"node_id", "ip", "port", "proto", "country_short", "status", "driver",
		"tcp_reachable", "tcp_latency_ms", "tunnel_connected", "egress_reachable",
		"egress_latency_ms", "sstp_port", "unlock",
	)
}
