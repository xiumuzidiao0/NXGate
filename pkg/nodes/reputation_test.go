package nodes

import (
	"testing"
	"time"

	"aimili-vpngate-go/pkg/config"
)

func TestReputationManager(t *testing.T) {
	tempDir := t.TempDir()
	rm := NewReputationManager(tempDir)

	ip := "198.51.100.1"
	nodeID := "198.51.100.1:1194"

	// Initial score should be 60
	if s := rm.GetScore(ip); s != 60 {
		t.Fatalf("expected initial score 60, got %d", s)
	}

	// Record a success
	rm.RecordSuccess(ip, nodeID)
	if s := rm.GetScore(ip); s != 65 {
		t.Fatalf("expected score 65 after success, got %d", s)
	}

	// Record uptime 3600 seconds (2 x 1800s -> +10)
	rm.RecordUptime(ip, nodeID, 3600)
	if s := rm.GetScore(ip); s != 67 { // 65 + 2 = 67 (3600/1800 = 2)
		t.Fatalf("expected score 67 after uptime, got %d", s)
	}

	// Record a quick drop failure (-25)
	rm.RecordFail(ip, nodeID, true)
	if s := rm.GetScore(ip); s != 42 {
		t.Fatalf("expected score 42 after quick drop fail, got %d", s)
	}

	// Re-load from disk
	rm2 := NewReputationManager(tempDir)
	if s := rm2.GetScore(ip); s != 42 {
		t.Fatalf("expected persisted score 42, got %d", s)
	}
}

func TestNodePoolAndReputationDebouncedPersistence(t *testing.T) {
	tempDir := t.TempDir()
	cfg := &config.Config{DataDir: tempDir}
	np := NewNodePool(cfg)
	np.SetPersistDebounce(100 * time.Millisecond)

	node := &Node{
		ID:           "198.51.100.77:443",
		IP:           "198.51.100.77",
		Port:         443,
		Proto:        "tcp",
		CountryShort: "JP",
		FirstSeen:    time.Now(),
		LastSeen:     time.Now(),
	}
	np.SetCandidatesForTest([]*Node{node})

	// Burst 10 rapid mutations within the debounce window.
	for i := 0; i < 10; i++ {
		np.Reputation().RecordSuccess(node.IP, node.ID)
		np.ApplyDeepProbeResult(node.ID, 20+i, true, true, 443, nil)
	}

	if err := np.Close(); err != nil {
		t.Fatalf("nodePool Close: %v", err)
	}
	if flushes := np.reputation.writer.FlushCount(); flushes != 1 {
		t.Fatalf("expected reputation burst of 10 writes to coalesce into 1 flush, got %d", flushes)
	}
	if flushes := np.storeWriter.FlushCount(); flushes != 1 {
		t.Fatalf("expected nodes_store burst of 10 writes to coalesce into 1 flush, got %d", flushes)
	}

	reloaded := NewNodePool(cfg)
	gotNode := reloaded.GetNodeByID(node.ID)
	if gotNode == nil || gotNode.ProbeStatus != "connected" || gotNode.LatencyMs != 29 || gotNode.SSTPPort != 443 {
		t.Fatalf("expected latest coalesced node state persisted after Close, got %+v", gotNode)
	}
	if score := reloaded.Reputation().GetScore(node.IP); score != 100 {
		t.Fatalf("expected coalesced reputation score 100, got %d", score)
	}
}
