package nodes

import (
	"context"
	"encoding/binary"
	"net"
	"strconv"
	"testing"
	"time"

	"aimili-vpngate-go/pkg/config"
)

func TestBlacklistRevival(t *testing.T) {
	dataDir := t.TempDir()
	bm := NewBlacklistManager(dataDir)

	// 1. Start a local dummy TCP listener simulating a genuine OpenVPN server responding to handshake
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen: %v", err)
	}
	defer ln.Close()

	_, pStr, _ := net.SplitHostPort(ln.Addr().String())
	livePort, _ := strconv.Atoi(pStr)

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				buf := make([]byte, 64)
				n, _ := c.Read(buf)
				if n >= 3 {
					resp := make([]byte, 16)
					binary.BigEndian.PutUint16(resp[0:2], 14)
					resp[2] = 0x40 // Opcode 8 (P_CONTROL_HARD_RESET_SERVER_V2)
					_, _ = c.Write(resp)
				}
			}(conn)
		}
	}()

	// 2. Mark the live node as blacklisted (failCount=2, so 3rd failure enters quarantine)
	liveNode := &Node{
		ID:           "live-node-1",
		IP:           "127.0.0.1",
		Port:         livePort,
		Proto:        "tcp",
		CountryShort: "JP",
		FailCount:    2,
	}
	bm.Mark(liveNode, "测试暂时故障", 15*time.Minute)

	// 3. Mark an unreachable dead node (failCount=2, so 3rd failure enters quarantine)
	deadNode := &Node{
		ID:           "dead-node-2",
		IP:           "127.0.0.1",
		Port:         59998, // assuming closed
		Proto:        "tcp",
		CountryShort: "US",
		FailCount:    2,
	}
	bm.Mark(deadNode, "彻底断开", 15*time.Minute)

	if bm.Count() != 2 {
		t.Fatalf("expected 2 blacklisted nodes initially, got %d", bm.Count())
	}

	// 4. Run probe and revive
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	revived, err := bm.ProbeAndRevive(ctx, nil)
	if err != nil {
		t.Fatalf("unexpected probe error: %v", err)
	}

	if len(revived) != 1 || revived[0].ID != "live-node-1" {
		t.Fatalf("expected 1 revived node ('live-node-1'), got %d", len(revived))
	}

	// Verify live node is no longer blacklisted
	if bm.IsBlacklisted("live-node-1") {
		t.Fatalf("expected live-node-1 to be un-blacklisted")
	}

	// Verify dead node remains blacklisted
	if !bm.IsBlacklisted("dead-node-2") {
		t.Fatalf("expected dead-node-2 to remain blacklisted")
	}
}

func TestTieredFailureDegradationAndQuarantine(t *testing.T) {
	dataDir := t.TempDir()
	bm := NewBlacklistManager(dataDir)

	testNode := &Node{
		ID:           "test-node:443",
		IP:           "1.2.3.4",
		Port:         443,
		CountryShort: "JP",
	}

	// 1. First Failure -> Level 1 Degraded (NOT blocked!)
	bm.Mark(testNode, "偶发握手超时", 15*time.Minute)
	if bm.IsBlacklisted(testNode.ID) {
		t.Fatalf("expected node NOT to be blacklisted on first failure (Level 1 Degraded)")
	}
	if bm.Count() != 0 {
		t.Fatalf("expected active blacklist count to be 0 for degraded node, got %d", bm.Count())
	}

	// 2. Second Failure -> Level 1 Degraded (Still NOT blocked!)
	bm.Mark(testNode, "再次超时", 15*time.Minute)
	if bm.IsBlacklisted(testNode.ID) {
		t.Fatalf("expected node NOT to be blacklisted on second failure (Level 1 Degraded)")
	}

	// 3. Third Failure -> Level 2 Quarantine (Blocked for 10 minutes!)
	bm.Mark(testNode, "第三次失败", 15*time.Minute)
	if !bm.IsBlacklisted(testNode.ID) {
		t.Fatalf("expected node to be quarantined on 3rd failure (Level 2 Quarantine)")
	}
	if bm.Count() != 1 {
		t.Fatalf("expected active blacklist count to be 1 for quarantined node, got %d", bm.Count())
	}

	// 4. Remove on success
	bm.Remove(testNode.ID)
	if bm.IsBlacklisted(testNode.ID) {
		t.Fatalf("expected node to be unblocked after Remove on success")
	}

	// 5. Severe Auth Failure -> Immediate Level 3 Hard Blacklist!
	authFailNode := &Node{
		ID:           "bad-auth:443",
		IP:           "5.6.7.8",
		Port:         443,
		CountryShort: "US",
	}
	bm.Mark(authFailNode, "身份认证失败 (AUTH_FAILED)", 15*time.Minute)
	if !bm.IsBlacklisted(authFailNode.ID) {
		t.Fatalf("expected immediate blacklist on AUTH_FAILED even on first failure")
	}
}

func TestIPLevelAndPermanentBlacklist(t *testing.T) {
	dataDir := t.TempDir()
	bm := NewBlacklistManager(dataDir)

	// 1. Test IP-level blocking
	bm.MarkManualWithOptions("198.51.100.1", "198.51.100.1", "JP", "恶意机房IP整机屏蔽", 24*time.Hour, "ip", false)

	// Verify all ports on this IP are blocked
	if !bm.IsNodeBlocked("198.51.100.1:443", "198.51.100.1") {
		t.Fatalf("expected 198.51.100.1:443 to be blocked by IP-level block")
	}
	if !bm.IsNodeBlocked("198.51.100.1:1194", "198.51.100.1") {
		t.Fatalf("expected 198.51.100.1:1194 to be blocked by IP-level block")
	}
	if !bm.IsBlacklisted("198.51.100.1:8080") {
		t.Fatalf("expected 198.51.100.1:8080 to be blocked via IsBlacklisted IP extraction")
	}

	// Verify another IP is NOT blocked
	if bm.IsNodeBlocked("198.51.100.2:443", "198.51.100.2") {
		t.Fatalf("expected 198.51.100.2:443 NOT to be blocked")
	}

	// 2. Test Permanent Tombstone blocking
	bm.MarkManualWithOptions("tombstone-node:443", "198.51.100.99", "US", "用户永久屏蔽", 0, "node", true)
	entry := bm.GetEntry("tombstone-node:443")
	if entry == nil || !entry.IsPermanent {
		t.Fatalf("expected entry to be marked permanent, got %+v", entry)
	}
	if !bm.IsBlacklisted("tombstone-node:443") {
		t.Fatalf("expected permanent entry to be blacklisted")
	}

	// Verify ProbeAndRevive will NOT revive permanent entry even if it's in the list
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	revived, err := bm.ProbeAndRevive(ctx, nil)
	if err != nil {
		t.Fatalf("unexpected error during revive: %v", err)
	}
	for _, r := range revived {
		if r.ID == "tombstone-node:443" {
			t.Fatalf("permanent node must NEVER be revived")
		}
	}

	// 3. Test ClearWithOptions: Clear temporary should leave permanent intact
	bm.MarkManualWithOptions("temp-node:443", "198.51.100.200", "US", "临时屏蔽", 1*time.Hour, "node", false)
	if !bm.IsBlacklisted("temp-node:443") {
		t.Fatalf("expected temp-node to be blacklisted")
	}

	// Clear temporary
	bm.ClearWithOptions(false)
	if bm.IsBlacklisted("temp-node:443") {
		t.Fatalf("expected temp-node to be cleared")
	}
	if !bm.IsBlacklisted("tombstone-node:443") {
		t.Fatalf("expected permanent tombstone-node to REMAIN blacklisted after clearing temporary")
	}

	// Clear permanent
	bm.ClearPermanent()
	if bm.IsBlacklisted("tombstone-node:443") {
		t.Fatalf("expected tombstone-node to be cleared after ClearPermanent")
	}
}

func TestShadowProtocolProbing(t *testing.T) {
	// 1. TCP OpenVPN Responsive Server -> Should verify true
	tcpLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen tcp: %v", err)
	}
	defer tcpLn.Close()

	_, tcpPortStr, _ := net.SplitHostPort(tcpLn.Addr().String())
	tcpPort, _ := strconv.Atoi(tcpPortStr)

	go func() {
		for {
			conn, err := tcpLn.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				buf := make([]byte, 64)
				n, _ := c.Read(buf)
				if n >= 3 {
					resp := make([]byte, 16)
					binary.BigEndian.PutUint16(resp[0:2], 14)
					resp[2] = 0x40 // Opcode 8
					_, _ = c.Write(resp)
				}
			}(conn)
		}
	}()

	if !VerifyShadowProtocolResponsiveness("127.0.0.1", tcpPort, "tcp", 2*time.Second) {
		t.Fatalf("expected responsive OpenVPN TCP listener to be verified as true")
	}

	// 2. TCP Fake Server (accepts but closes immediately with zero response) -> Should verify false!
	fakeLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen fake tcp: %v", err)
	}
	defer fakeLn.Close()

	_, fakePortStr, _ := net.SplitHostPort(fakeLn.Addr().String())
	fakePort, _ := strconv.Atoi(fakePortStr)

	go func() {
		for {
			conn, err := fakeLn.Accept()
			if err != nil {
				return
			}
			conn.Close() // immediately close without replying
		}
	}()

	if VerifyShadowProtocolResponsiveness("127.0.0.1", fakePort, "tcp", 1*time.Second) {
		t.Fatalf("expected fake silent TCP listener to be rejected (false)")
	}

	// 3. UDP OpenVPN Responsive Server -> Should verify true
	udpAddr, err := net.ResolveUDPAddr("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to resolve udp: %v", err)
	}
	udpConn, err := net.ListenUDP("udp", udpAddr)
	if err != nil {
		t.Fatalf("failed to listen udp: %v", err)
	}
	defer udpConn.Close()

	_, udpPortStr, _ := net.SplitHostPort(udpConn.LocalAddr().String())
	udpPort, _ := strconv.Atoi(udpPortStr)

	go func() {
		buf := make([]byte, 256)
		for {
			n, rAddr, err := udpConn.ReadFrom(buf)
			if err != nil {
				return
			}
			if n >= 1 {
				resp := make([]byte, 14)
				resp[0] = 0x40 // Opcode 8
				_, _ = udpConn.WriteTo(resp, rAddr)
			}
		}
	}()

	if !VerifyShadowProtocolResponsiveness("127.0.0.1", udpPort, "udp", 2*time.Second) {
		t.Fatalf("expected responsive OpenVPN UDP listener to be verified as true")
	}
}

func TestCIDRSubnetBlacklist(t *testing.T) {
	dataDir := t.TempDir()
	bm := NewBlacklistManager(dataDir)

	// 1. Manually block entire subnet: 198.51.100.0/24
	bm.MarkManualWithOptions("198.51.100.0/24", "198.51.100.0/24", "US", "Block rogue ASN subnet", 0, "cidr", true)

	// 2. Test IP in subnet
	if !bm.IsNodeBlocked("node-1", "198.51.100.1") {
		t.Errorf("expected 198.51.100.1 to be blocked by CIDR 198.51.100.0/24")
	}
	if !bm.IsNodeBlocked("198.51.100.99:443", "198.51.100.99") {
		t.Errorf("expected 198.51.100.99 to be blocked by CIDR 198.51.100.0/24")
	}
	if !bm.IsNodeBlocked("198.51.100.254:1194", "") {
		t.Errorf("expected 198.51.100.254:1194 to be blocked by CIDR 198.51.100.0/24 via host:port ID")
	}

	// 3. Test IP outside subnet
	if bm.IsNodeBlocked("node-outside", "198.51.101.1") {
		t.Errorf("expected 198.51.101.1 NOT to be blocked")
	}
	if bm.IsNodeBlocked("203.0.113.5", "203.0.113.5") {
		t.Errorf("expected 203.0.113.5 NOT to be blocked")
	}

	// 4. Test deriving /24 from single host IP with scope="cidr"
	bm.MarkManualWithOptions("203.0.113.88", "203.0.113.88", "JP", "Block Tokyo hosting block", 0, "cidr", true)
	if !bm.IsNodeBlocked("any-node", "203.0.113.1") {
		t.Errorf("expected 203.0.113.1 to be blocked by derived /24")
	}
	if !bm.IsNodeBlocked("any-node", "203.0.113.200") {
		t.Errorf("expected 203.0.113.200 to be blocked by derived /24")
	}
	if bm.IsNodeBlocked("any-node", "203.0.114.1") {
		t.Errorf("expected 203.0.114.1 NOT to be blocked")
	}

	// 5. Test persistence & reload
	bmReloaded := NewBlacklistManager(dataDir)
	if !bmReloaded.IsNodeBlocked("reloaded-node", "198.51.100.42") {
		t.Errorf("expected reloaded blacklist to retain CIDR block for 198.51.100.42")
	}

	// 6. Test NodePool integration: candidates in CIDR are filtered out dynamically
	cfg := &config.Config{DataDir: dataDir}
	pool := NewNodePool(cfg)
	// Inject candidates
	pool.SetCandidatesForTest([]*Node{
		{ID: "node-ok", IP: "10.0.0.1", Ping: 10, Score: 100},
		{ID: "node-blocked-cidr", IP: "198.51.100.22", Ping: 10, Score: 100},
		{ID: "node-blocked-cidr2", IP: "203.0.113.9", Ping: 10, Score: 100},
	})
	pool.RebuildCandidates()
	candidates := pool.GetCandidates()
	if len(candidates) != 1 || candidates[0].ID != "node-ok" {
		t.Errorf("expected only node-ok in candidates, got %d candidates", len(candidates))
	}

	// 7. Remove CIDR rule
	bmReloaded.Remove("198.51.100.0/24")
	if bmReloaded.IsNodeBlocked("reloaded-node", "198.51.100.42") {
		t.Errorf("expected 198.51.100.42 to be unblocked after removing CIDR rule")
	}
}
