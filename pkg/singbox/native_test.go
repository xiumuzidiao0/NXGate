package singbox

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseOutboundSpecAndConfigPatching(t *testing.T) {
	if spec, err := ParseOutboundSpec("direct"); err != nil || spec != nil {
		t.Fatalf("expected nil spec for direct, got spec=%+v err=%v", spec, err)
	}
	if spec, err := ParseOutboundSpec(""); err != nil || spec != nil {
		t.Fatalf("expected nil spec for empty, got spec=%+v err=%v", spec, err)
	}

	s1, err := ParseOutboundSpec("127.0.0.1:7928")
	if err != nil || s1 == nil || s1.Type != "socks" || s1.Server != "127.0.0.1" || s1.Port != 7928 {
		t.Fatalf("unexpected bare host:port spec: %+v err=%v", s1, err)
	}
	if s1.URL() != "socks5://127.0.0.1:7928" {
		t.Fatalf("unexpected canonical URL: %s", s1.URL())
	}

	s2, err := ParseOutboundSpec("socks5://vpn_u:p%40ss@[::1]:1080")
	if err != nil || s2 == nil || s2.Type != "socks" || s2.Server != "::1" || s2.Port != 1080 || s2.Username != "vpn_u" || s2.Password != "p@ss" {
		t.Fatalf("unexpected ipv6 auth spec: %+v err=%v", s2, err)
	}

	s3, err := ParseOutboundSpec("http://proxy.internal:8080")
	if err != nil || s3 == nil || s3.Type != "http" || s3.URL() != "http://proxy.internal:8080" {
		t.Fatalf("unexpected http spec: %+v err=%v", s3, err)
	}

	if _, err := ParseOutboundSpec("ftp://127.0.0.1:21"); err == nil {
		t.Fatal("expected unsupported scheme error")
	}
	if _, err := ParseOutboundSpec("127.0.0.1:99999"); err == nil {
		t.Fatal("expected invalid port error")
	}

	// Verify ApplyOutboundToConfig preserves REALITY public_key_* markers while replacing out-*.
	doc := map[string]any{
		"inbounds": []any{map[string]any{"tag": "VLESS-REALITY-8443.json", "type": "vless"}},
		"outbounds": []any{
			map[string]any{"type": "direct"},
			map[string]any{"tag": "public_key_abc123", "type": "direct"},
			map[string]any{"tag": "out-VLESS-REALITY-8443.json", "type": "socks", "server": "127.0.0.1", "server_port": 7000},
		},
		"route": map[string]any{
			"rules": []any{
				map[string]any{"inbound": []any{"VLESS-REALITY-8443.json"}, "outbound": "out-VLESS-REALITY-8443.json"},
			},
		},
	}

	ApplyOutboundToConfig(doc, "VLESS-REALITY-8443.json", s2)
	obs := doc["outbounds"].([]any)
	foundPubKey := false
	foundNewOut := false
	for _, item := range obs {
		m := item.(map[string]any)
		if m["tag"] == "public_key_abc123" {
			foundPubKey = true
		}
		if m["tag"] == "out-VLESS-REALITY-8443.json" && m["server"] == "::1" && m["server_port"] == 1080 && m["username"] == "vpn_u" {
			foundNewOut = true
		}
	}
	if !foundPubKey || !foundNewOut || len(obs) != 3 {
		t.Fatalf("unexpected patched outbounds: %+v", obs)
	}

	// Switching back to direct removes out-* and routes inbound to "direct" while keeping public_key_*.
	ApplyOutboundToConfig(doc, "VLESS-REALITY-8443.json", nil)
	obs = doc["outbounds"].([]any)
	if len(obs) != 2 {
		t.Fatalf("expected 2 outbounds after switching to direct, got %+v", obs)
	}
	rules := doc["route"].(map[string]any)["rules"].([]any)
	if len(rules) != 1 || rules[0].(map[string]any)["outbound"] != "direct" {
		t.Fatalf("expected direct route rule, got %+v", rules)
	}
}

func TestNativeManagerFullLifecycleAndRollback(t *testing.T) {
	baseDir := t.TempDir()
	reloads := 0
	var checkErr error

	nm := NewNativeManager(baseDir, "")
	nm.ServerAddr = "198.51.100.10"
	nm.VersionFunc = func(context.Context) string { return "1.12.0" }
	nm.RunningFunc = func() (bool, int) { return true, 4321 }
	nm.CheckFunc = func(context.Context) error { return checkErr }
	nm.ReloadFunc = func(context.Context) error {
		reloads++
		return nil
	}
	if err := os.MkdirAll(nm.ConfDir, 0755); err != nil {
		t.Fatalf("mkdir conf: %v", err)
	}

	client := NewNativeClient(nm)
	ctx := context.Background()

	if !client.IsInstalled() {
		t.Fatal("expected native client IsInstalled() true when ConfDir exists")
	}

	protos, err := client.GetProtocols(ctx)
	if err != nil || len(protos) < 20 {
		t.Fatalf("expected full default protocols natively, got %d err=%v", len(protos), err)
	}

	// 1. Add VLESS-REALITY with chained SOCKS5 outbound.
	nRel, err := client.AddNode(ctx, "reality", "18443", "auto", "www.apple.com", "socks5://u1:p1@127.0.0.1:7928")
	if err != nil {
		t.Fatalf("AddNode reality: %v", err)
	}
	if nRel.Protocol != "VLESS-REALITY" || nRel.Port != 18443 || nRel.SNI != "www.apple.com" || nRel.PBK == "" || nRel.Flow != "xtls-rprx-vision" {
		t.Fatalf("unexpected reality node: %+v", nRel)
	}
	if nRel.Outbound != "socks5://u1:p1@127.0.0.1:7928" || !strings.HasPrefix(nRel.URL, "vless://") || !strings.Contains(nRel.URL, "pbk="+nRel.PBK) {
		t.Fatalf("unexpected reality outbound/url: %+v", nRel)
	}

	// Verify X25519 key derivation matches stored private key in JSON.
	rawRel, err := os.ReadFile(filepath.Join(nm.ConfDir, nRel.Name))
	if err != nil {
		t.Fatalf("read reality conf: %v", err)
	}
	var relDoc map[string]any
	if err := json.Unmarshal(rawRel, &relDoc); err != nil {
		t.Fatalf("unmarshal reality conf: %v", err)
	}
	privKey := relDoc["inbounds"].([]any)[0].(map[string]any)["tls"].(map[string]any)["reality"].(map[string]any)["private_key"].(string)
	derivedPub, err := deriveRealityPublicKey(privKey)
	if err != nil || derivedPub != nRel.PBK {
		t.Fatalf("expected derived public key %q == %q (err=%v)", derivedPub, nRel.PBK, err)
	}

	// 2. Add Hysteria2, TUIC, Shadowsocks 2022, Trojan, AnyTLS, Socks5, VMess-WS, VLESS-WS-TLS.
	nHy2, err := client.AddNode(ctx, "hy2", "18444", "auto", "auto", "direct")
	if err != nil {
		t.Fatalf("AddNode hy2: %v", err)
	}
	if nHy2.Protocol != "Hysteria2" || !strings.Contains(nHy2.URL, "pinSHA256=") {
		t.Fatalf("unexpected hy2 node: %+v", nHy2)
	}

	if _, err := client.AddNode(ctx, "tuic", "18445", "auto", "auto", "direct"); err != nil {
		t.Fatalf("AddNode tuic: %v", err)
	}
	nSS, err := client.AddNode(ctx, "ss", "18446", "auto", "2022-blake3-aes-128-gcm", "direct")
	if err != nil {
		t.Fatalf("AddNode ss: %v", err)
	}
	if nSS.Protocol != "Shadowsocks" || nSS.SSMethod != "2022-blake3-aes-128-gcm" || !strings.HasPrefix(nSS.URL, "ss://") {
		t.Fatalf("unexpected ss node: %+v", nSS)
	}
	if _, err := client.AddNode(ctx, "trojan", "18447", "auto", "auto", "direct"); err != nil {
		t.Fatalf("AddNode trojan: %v", err)
	}
	if _, err := client.AddNode(ctx, "anytls", "18448", "auto", "auto", "direct"); err != nil {
		t.Fatalf("AddNode anytls: %v", err)
	}
	if _, err := client.AddNode(ctx, "socks", "18449", "auto", "myuser", "direct"); err != nil {
		t.Fatalf("AddNode socks: %v", err)
	}
	if _, err := client.AddNode(ctx, "ws", "18450", "auto", "auto", "direct"); err != nil {
		t.Fatalf("AddNode ws: %v", err)
	}
	nVWS, err := client.AddNode(ctx, "vws", "18451", "auto", "cdn.example.com", "direct")
	if err != nil {
		t.Fatalf("AddNode vws: %v", err)
	}
	if nVWS.Host != "cdn.example.com" || !strings.Contains(nVWS.URL, "cdn.example.com") {
		t.Fatalf("unexpected vws node: %+v", nVWS)
	}

	// Verify status reflects 9 nodes and native-go runtime metadata.
	st, err := client.GetStatus(ctx)
	if err != nil || !st.OK || !st.Installed || !st.Core.Running || st.Core.PID != 4321 || st.NodeCount != 9 {
		t.Fatalf("unexpected native status: %+v err=%v", st, err)
	}

	// 3. SetOutbound across all nodes and single node.
	obAll, err := client.SetOutbound(ctx, "all", "http://127.0.0.1:8080")
	if err != nil || !obAll.OK || obAll.UpdatedCount != 9 || obAll.Outbound != "http://127.0.0.1:8080" {
		t.Fatalf("SetOutbound all failed: %+v err=%v", obAll, err)
	}
	obOne, err := client.SetOutbound(ctx, nRel.Name, "direct")
	if err != nil || !obOne.OK || obOne.Node == nil || obOne.Node.Outbound != "direct" {
		t.Fatalf("SetOutbound single failed: %+v err=%v", obOne, err)
	}

	// 4. Verify automatic rollback on sing-box check failure for AddNode & SetOutbound.
	checkErr = errors.New("mock sing-box check failure")
	if _, err := client.AddNode(ctx, "reality", "18499", "auto", "www.cloudflare.com", "direct"); err == nil {
		t.Fatal("expected AddNode to fail when check fails")
	}
	if _, statErr := os.Stat(filepath.Join(nm.ConfDir, "VLESS-REALITY-18499.json")); !os.IsNotExist(statErr) {
		t.Fatal("expected failed AddNode config to be rolled back / removed")
	}

	if _, err := client.SetOutbound(ctx, nRel.Name, "socks5://127.0.0.1:9999"); err == nil {
		t.Fatal("expected SetOutbound to fail when check fails")
	}
	afterRollback, err := nm.ParseNodeFile(filepath.Join(nm.ConfDir, nRel.Name))
	if err != nil || afterRollback.Outbound != "direct" {
		t.Fatalf("expected SetOutbound rollback to preserve outbound=direct, got %+v err=%v", afterRollback, err)
	}
	checkErr = nil

	// 5. Path traversal defense & DeleteNode.
	if err := client.DeleteNode(ctx, "../config.json"); err == nil {
		t.Fatal("expected path traversal rejection")
	}
	if err := client.DeleteNode(ctx, nHy2.Name); err != nil {
		t.Fatalf("DeleteNode single: %v", err)
	}
	listAfterDel, err := client.ListNodes(ctx)
	if err != nil || len(listAfterDel) != 8 {
		t.Fatalf("expected 8 nodes after single delete, got %d err=%v", len(listAfterDel), err)
	}
	if err := client.DeleteNode(ctx, "all"); err != nil {
		t.Fatalf("DeleteNode all: %v", err)
	}
	listEmpty, err := client.ListNodes(ctx)
	if err != nil || len(listEmpty) != 0 {
		t.Fatalf("expected 0 nodes after delete all, got %d err=%v", len(listEmpty), err)
	}
	if reloads < 12 {
		t.Fatalf("expected service reloads on mutations, got %d", reloads)
	}

	// Verify base config.json has direct outbound and route.final="direct".
	rawBase, err := os.ReadFile(nm.ConfigPath)
	if err != nil {
		t.Fatalf("read base config.json: %v", err)
	}
	if !strings.Contains(string(rawBase), `"final": "direct"`) {
		t.Fatalf("expected base config.json route.final=direct, got:\n%s", string(rawBase))
	}
}

// TestNativeManagerRealSingBoxCheck validates Go-generated configs against a locally
// installed sing-box binary (if present), catching schema deprecations in newer cores.
func TestNativeManagerRealSingBoxCheck(t *testing.T) {
	realBin := resolveRealSingBoxBinary("")
	if realBin == "" {
		t.Skip("no real sing-box binary installed on host")
	}

	baseDir := t.TempDir()
	nm := NewNativeManager(baseDir, realBin)
	nm.ServerAddr = "198.51.100.10"
	nm.ReloadFunc = func(context.Context) error { return nil }
	if err := os.MkdirAll(nm.ConfDir, 0755); err != nil {
		t.Fatalf("mkdir conf: %v", err)
	}

	ctx := context.Background()
	cases := []struct {
		proto    string
		port     string
		extra    string
		outbound string
	}{
		{"reality", "28443", "www.microsoft.com", "socks5://u:p@127.0.0.1:7928"},
		{"rh2", "28444", "www.apple.com", "direct"},
		{"hy2", "28445", "auto", "http://127.0.0.1:8080"},
		{"tuic", "28446", "auto", "direct"},
		{"ss", "28447", "2022-blake3-aes-128-gcm", "direct"},
		{"trojan", "28448", "auto", "direct"},
		{"anytls", "28449", "auto", "direct"},
		{"socks", "28450", "testuser", "direct"},
		{"direct", "28451", "1.1.1.1:443", "direct"},
		{"ws", "28452", "auto", "direct"},
		{"tcp", "28453", "auto", "direct"},
		{"http", "28454", "auto", "direct"},
		{"vws", "28455", "cdn.example.com", "direct"},
	}

	for _, tc := range cases {
		node, err := nm.AddNode(ctx, tc.proto, tc.port, "auto", tc.extra, tc.outbound)
		if err != nil {
			t.Errorf("real sing-box check failed for proto=%s: %v", tc.proto, err)
			continue
		}
		if node == nil || node.Name == "" {
			t.Errorf("expected parsed node for proto=%s", tc.proto)
		}
	}
}
