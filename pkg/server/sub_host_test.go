package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"aimili-vpngate-go/pkg/config"
	"aimili-vpngate-go/pkg/singbox"
)

func TestParsePublicIPResponse(t *testing.T) {
	trace := "fl=12f34\nh=one.one.one.one\nip=203.0.113.77\nts=123\n"
	if got := parsePublicIPResponse([]byte(trace)); got != "203.0.113.77" {
		t.Fatalf("expected 203.0.113.77 from trace, got %q", got)
	}
	if got := parsePublicIPResponse([]byte("198.51.100.88\n")); got != "198.51.100.88" {
		t.Fatalf("expected plain IPv4 198.51.100.88, got %q", got)
	}
	if got := parsePublicIPResponse([]byte("ip=10.0.0.1\n")); got != "" {
		t.Fatalf("expected private IP from trace rejected, got %q", got)
	}
	if got := parsePublicIPResponse([]byte("192.168.1.5")); got != "" {
		t.Fatalf("expected private plain IP rejected, got %q", got)
	}
}

func TestResolveSubHostAndBuildSubURLPriority(t *testing.T) {
	// 1. Auto-detect overrides private request host (10.x / 192.168.x / 127.0.0.1) while preserving port.
	cfg := &config.Config{
		DataDir:  t.TempDir(),
		UIHost:   "0.0.0.0",
		UIPort:   8787,
		SubToken: "tokabc",
	}
	probeCalls := 0
	s := &Server{
		cfg: cfg,
		publicIPProbeFunc: func(context.Context) string {
			probeCalls++
			return "203.0.113.99"
		},
	}

	reqLAN := httptest.NewRequest(http.MethodGet, "http://192.168.1.50:8787/api/singbox/overview", nil)
	reqLAN.Host = "192.168.1.50:8787"
	host, src := s.resolveSubHost(reqLAN)
	if singbox.IsNonPublicHost(host) || (host != "203.0.113.99" && src != "auto_interface") {
		t.Fatalf("unexpected resolved public host: (%q, %q)", host, src)
	}
	if got := s.buildGenericSubURL(reqLAN); !strings.HasPrefix(got, "http://"+host+":8787/tokabc/api/singbox/subscription") {
		t.Fatalf("expected auto public IP in sub URL with port preserved, got %q", got)
	}

	// 2. Public request host (reverse proxy domain) is kept directly without external probe.
	beforeCalls := probeCalls
	reqPub := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/singbox/overview", nil)
	reqPub.Header.Set("X-Forwarded-Host", "gw.example.com:8443")
	reqPub.Header.Set("X-Forwarded-Proto", "https")
	gotHost, gotSrc := s.resolveSubHost(reqPub)
	if gotHost != "gw.example.com" || gotSrc != "request" {
		t.Fatalf("expected (gw.example.com, request), got (%q, %q)", gotHost, gotSrc)
	}
	if probeCalls != beforeCalls {
		t.Fatalf("expected no external IP probe when request host is public")
	}
	if got := s.buildGenericSubURL(reqPub); got != "https://gw.example.com:8443/tokabc/api/singbox/subscription" {
		t.Fatalf("unexpected public reverse-proxy sub URL: %q", got)
	}

	// 3. Explicit custom SubHost overrides both private LAN and public request headers (including IPv6).
	if err := cfg.UpdateSettingsWithPresence(config.SettingsDTO{SubHost: "[2001:db8::1]"}, map[string]bool{"sub_host": true}, nil); err != nil {
		t.Fatalf("update sub_host: %v", err)
	}
	gotHost, gotSrc = s.resolveSubHost(reqLAN)
	if gotHost != "2001:db8::1" || gotSrc != "custom" {
		t.Fatalf("expected (2001:db8::1, custom), got (%q, %q)", gotHost, gotSrc)
	}
	if got := s.buildGenericSubURL(reqLAN); got != "http://[2001:db8::1]:8787/tokabc/api/singbox/subscription" {
		t.Fatalf("expected bracketed IPv6 custom sub URL, got %q", got)
	}
	if got := s.buildClashSubURL(reqPub); got != "https://[2001:db8::1]:8443/tokabc/api/singbox/subscription/clash" {
		t.Fatalf("expected bracketed IPv6 custom clash URL, got %q", got)
	}
}

func TestRewritePrivateAndCustomHostInSubscriptions(t *testing.T) {
	vmPayload, _ := json.Marshal(map[string]any{
		"v": 2, "ps": "nxgate-tcp-10.0.0.5", "add": "10.0.0.5", "port": "10086", "id": "u1", "net": "tcp",
	})
	vmURL := "vmess://" + base64.StdEncoding.EncodeToString(vmPayload)

	input := []singbox.Node{
		{
			Name: "VLESS-REALITY-443.json", Protocol: "VLESS-REALITY", RawProtocol: "vless",
			Port: 443, Address: "172.17.0.1", UUID: "11111111-2222-3333-4444-555555555555",
			PBK: "pubkey", SNI: "www.apple.com", Flow: "xtls-rprx-vision",
			URL: "vless://11111111-2222-3333-4444-555555555555@172.17.0.1:443?encryption=none&security=reality&sni=www.apple.com&pbk=pubkey#nxgate-reality-172.17.0.1",
		},
		{
			Name: "VMess-TCP-10086.json", Protocol: "VMess-TCP", RawProtocol: "vmess",
			Port: 10086, Address: "10.0.0.5", UUID: "u1", Network: "tcp", URL: vmURL,
		},
		{
			Name: "VLESS-WS-TLS-443.json", Protocol: "VLESS-WS-TLS", RawProtocol: "vless",
			Port: 443, Address: "cdn.example.com", Host: "cdn.example.com", UUID: "u2", Network: "ws",
			URL: "vless://u2@cdn.example.com:443?encryption=none&security=tls&type=ws&host=cdn.example.com&path=/ws#nxgate-ws-cdn.example.com",
		},
		{
			Name: "Hysteria2-8443.json", Protocol: "Hysteria2", RawProtocol: "hysteria2",
			Port: 8443, Address: "198.51.100.1", Password: "pw",
			URL: "hysteria2://pw@198.51.100.1:8443?alpn=h3&insecure=1#nxgate-hy2-198.51.100.1",
		},
	}

	// Auto mode replaces private IPs (172.17.0.1, 10.0.0.5), keeps CDN domain and public IP.
	autoRaw := GenerateRawSubscription(input, "203.0.113.10")
	if !strings.Contains(autoRaw[0], "@203.0.113.10:443") || strings.Contains(autoRaw[0], "172.17.0.1") {
		t.Fatalf("expected private docker IP rewritten in raw vless URL, got %s", autoRaw[0])
	}
	vmDec, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(autoRaw[1], "vmess://"))
	if err != nil {
		t.Fatalf("decode rewritten vmess URL: %v", err)
	}
	if !strings.Contains(string(vmDec), `"add":"203.0.113.10"`) || !strings.Contains(string(vmDec), `"ps":"nxgate-tcp-203.0.113.10"`) {
		t.Fatalf("expected private IP rewritten in vmess JSON, got %s", string(vmDec))
	}
	if !strings.Contains(autoRaw[2], "@cdn.example.com:443") {
		t.Fatalf("expected CDN domain preserved, got %s", autoRaw[2])
	}
	if !strings.Contains(autoRaw[3], "@198.51.100.1:8443") {
		t.Fatalf("expected existing public IP preserved in auto mode, got %s", autoRaw[3])
	}

	// Ensure passwords/fragments containing "-auto" are not corrupted when replacing @auto.
	autoSafe := GenerateRawSubscription([]singbox.Node{{
		Name: "Hy2-Auto.json", Protocol: "Hysteria2", RawProtocol: "hysteria2",
		Port: 8443, Address: "auto", Password: "my-auto-password",
		URL: "hysteria2://my-auto-password@auto:8443?insecure=1&sni=auto#nxgate-hy2-auto",
	}}, "203.0.113.10")
	if !strings.Contains(autoSafe[0], "my-auto-password@203.0.113.10:8443") ||
		!strings.Contains(autoSafe[0], "sni=203.0.113.10") ||
		!strings.HasSuffix(autoSafe[0], "#nxgate-hy2-203.0.113.10") {
		t.Fatalf("expected safe @auto/sni=auto rewrite without corrupting password, got %s", autoSafe[0])
	}

	// Clash YAML must strip brackets from IPv6 server addresses.
	clashIPv6 := GenerateClashYAML([]singbox.Node{{
		Name: "Hy2-V6.json", Protocol: "Hysteria2", RawProtocol: "hysteria2",
		Port: 8443, Address: "[2001:db8::1]", Password: "pw",
	}}, "")
	if !strings.Contains(clashIPv6, "server: 2001:db8::1\n") {
		t.Fatalf("expected bare IPv6 in Clash YAML, got:\n%s", clashIPv6)
	}

	// Auto mode in Clash YAML also replaces private IPs.
	clash := GenerateClashYAML(input, "203.0.113.10")
	if strings.Contains(clash, "server: 172.17.0.1") || strings.Contains(clash, "server: 10.0.0.5") {
		t.Fatalf("expected no private IPs in Clash YAML:\n%s", clash)
	}
	if !strings.Contains(clash, "server: 203.0.113.10") || !strings.Contains(clash, "server: cdn.example.com") {
		t.Fatalf("expected rewritten public IP and preserved CDN domain in Clash YAML:\n%s", clash)
	}

	// Custom mode overrides stale public IP (198.51.100.1) too, while still keeping dedicated CDN domain (cdn.example.com).
	customNodes := applySubHostToNodes(input, "vpn.example.com", "custom")
	if customNodes[3].Address != "vpn.example.com" || !strings.Contains(customNodes[3].URL, "@vpn.example.com:8443") {
		t.Fatalf("expected custom host to override non-CDN node, got %+v", customNodes[3])
	}
	if customNodes[2].Address != "cdn.example.com" || !strings.Contains(customNodes[2].URL, "@cdn.example.com:443") {
		t.Fatalf("expected dedicated CDN domain preserved under custom host, got %+v", customNodes[2])
	}
}

func TestDetectSubHostEndpointIsAdminOnly(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/singbox/subscription/detect-host", nil)
	if isPublicSubscriptionRequest(req, req.URL.Path) {
		t.Fatal("detect-host must remain admin-only, not a public subscription bypass route")
	}

	cfg := &config.Config{DataDir: t.TempDir(), UIHost: "0.0.0.0", UIPort: 8787}
	s := &Server{
		cfg: cfg,
		publicIPProbeFunc: func(context.Context) string {
			return "203.0.113.55"
		},
	}
	w := httptest.NewRecorder()
	s.handleDetectSubHost(w, httptest.NewRequest(http.MethodGet, "http://10.0.0.2:8787/api/singbox/subscription/detect-host?refresh=1", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal detect-host response: %v", err)
	}
	if resp["ok"] != true || resp["effective_sub_host"] == "" || resp["sub_host_source"] == "" {
		t.Fatalf("unexpected detect-host response: %+v", resp)
	}
}
