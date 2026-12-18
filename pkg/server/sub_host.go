package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"aimili-vpngate-go/pkg/singbox"
)

const (
	publicIPPositiveCacheTTL = 30 * time.Minute
	publicIPNegativeCacheTTL = 2 * time.Minute
	publicIPProbeTimeout     = 2500 * time.Millisecond
)

var publicIPEchoEndpoints = []string{
	"https://one.one.one.one/cdn-cgi/trace",
	"https://api.ipify.org",
	"https://ifconfig.me/ip",
}

func parsePublicIPResponse(body []byte) string {
	text := strings.TrimSpace(string(body))
	if text == "" {
		return ""
	}
	// Cloudflare cdn-cgi/trace format contains "ip=<addr>" line.
	if strings.Contains(text, "ip=") {
		for _, line := range strings.Split(text, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "ip=") {
				cand := strings.TrimSpace(strings.TrimPrefix(line, "ip="))
				if ip := net.ParseIP(cand); ip != nil && !singbox.IsNonPublicIP(ip) {
					return ip.String()
				}
			}
		}
		return ""
	}
	// Plain text IP echo response.
	firstLine := strings.TrimSpace(strings.Split(text, "\n")[0])
	if ip := net.ParseIP(firstLine); ip != nil && !singbox.IsNonPublicIP(ip) {
		return ip.String()
	}
	return ""
}

func defaultProbePublicIP(ctx context.Context) string {
	transport := &http.Transport{
		Proxy: nil, // Bypass HTTP_PROXY env so we detect the server's own public IP.
		DialContext: (&net.Dialer{
			Timeout:   publicIPProbeTimeout,
			KeepAlive: -1,
		}).DialContext,
		TLSHandshakeTimeout: publicIPProbeTimeout,
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		Timeout:   publicIPProbeTimeout,
	}

	for _, endpoint := range publicIPEchoEndpoints {
		if ctx.Err() != nil {
			return ""
		}
		reqCtx, cancel := context.WithTimeout(ctx, publicIPProbeTimeout)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
		if err != nil {
			cancel()
			continue
		}
		req.Header.Set("User-Agent", "NXGate-HostDetect/1.0")
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		cancel()
		if readErr != nil || resp.StatusCode != http.StatusOK {
			continue
		}
		if ip := parsePublicIPResponse(data); ip != "" {
			return ip
		}
	}
	return ""
}

// detectPublicIP resolves the host's public IP via local non-virtual interfaces first,
// falling back to cached external IP echo endpoints when behind NAT.
func (s *Server) detectPublicIP(ctx context.Context, forceRefresh bool) (string, string) {
	if ifaceIP := singbox.DetectPublicInterfaceIP(); ifaceIP != "" {
		return ifaceIP, "auto_interface"
	}

	now := time.Now()
	if !forceRefresh {
		s.publicIPMu.Lock()
		if !s.publicIPCachedAt.IsZero() {
			ttl := publicIPNegativeCacheTTL
			if s.publicIPCache != "" {
				ttl = publicIPPositiveCacheTTL
			}
			if now.Sub(s.publicIPCachedAt) < ttl {
				ip := s.publicIPCache
				s.publicIPMu.Unlock()
				if ip != "" {
					return ip, "auto_public"
				}
				return "", ""
			}
		}
		s.publicIPMu.Unlock()
	}

	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()

	probeFn := s.publicIPProbeFunc
	if probeFn == nil {
		probeFn = defaultProbePublicIP
	}
	detected := strings.TrimSpace(probeFn(probeCtx))
	if ip := net.ParseIP(detected); ip != nil && !singbox.IsNonPublicIP(ip) {
		detected = ip.String()
	} else {
		detected = ""
	}

	s.publicIPMu.Lock()
	s.publicIPCache = detected
	s.publicIPCachedAt = time.Now()
	s.publicIPMu.Unlock()

	if detected != "" {
		return detected, "auto_public"
	}
	return "", ""
}

func requestHostHeader(r *http.Request) string {
	if r == nil {
		return ""
	}
	forwarded := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Host"), ",")[0])
	if forwarded != "" {
		return forwarded
	}
	return strings.TrimSpace(r.Host)
}

func extractPortFromHostHeader(hostHeader string) string {
	h := strings.TrimSpace(hostHeader)
	if h == "" {
		return ""
	}
	if strings.Contains(h, ":") {
		if _, port, err := net.SplitHostPort(h); err == nil {
			return port
		}
	}
	return ""
}

// resolveSubHost determines the clean host/domain/IP and resolution source for
// subscription URLs and sing-box node endpoints.
// Priority: custom cfg.SubHost -> public request host -> public cfg.UIHost -> auto-detected public IP -> fallback.
func (s *Server) resolveSubHost(r *http.Request) (string, string) {
	if s.cfg != nil {
		if custom := s.cfg.GetSubHost(); custom != "" {
			return custom, "custom"
		}
	}

	reqHost := extractHostFromRequest(requestHostHeader(r))
	if reqHost != "" && !singbox.IsNonPublicHost(reqHost) {
		return reqHost, "request"
	}

	if s.cfg != nil {
		cfgHost := strings.Trim(strings.TrimSpace(s.cfg.UIHost), "[]")
		if cfgHost != "" && !singbox.IsNonPublicHost(cfgHost) {
			return cfgHost, "config"
		}
	}

	var ctx context.Context
	if r != nil {
		ctx = r.Context()
	}
	if autoIP, autoSrc := s.detectPublicIP(ctx, false); autoIP != "" {
		return autoIP, autoSrc
	}

	if reqHost != "" && !strings.EqualFold(reqHost, "0.0.0.0") && reqHost != "::" {
		return reqHost, "fallback"
	}
	if s.cfg != nil {
		cfgHost := strings.Trim(strings.TrimSpace(s.cfg.UIHost), "[]")
		if cfgHost != "" && cfgHost != "0.0.0.0" && cfgHost != "::" {
			return cfgHost, "fallback"
		}
	}
	return "", "fallback"
}

// rewriteShareURLHost updates the server endpoint inside a sing-box share link
// (URI schemes and base64-encoded vmess:// JSON), preserving port, credentials, and query params.
func rewriteShareURLHost(rawURL, oldHost, newHost string) string {
	rawURL = strings.TrimSpace(rawURL)
	newHost = strings.Trim(strings.TrimSpace(newHost), "[]")
	if rawURL == "" || newHost == "" {
		return rawURL
	}

	if strings.HasPrefix(strings.ToLower(rawURL), "vmess://") {
		payload := strings.TrimPrefix(rawURL, rawURL[:len("vmess://")])
		decoded, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			decoded, err = base64.RawStdEncoding.DecodeString(payload)
			if err != nil {
				return rawURL
			}
		}
		var doc map[string]any
		if err := json.Unmarshal(decoded, &doc); err != nil {
			return rawURL
		}
		prevAdd, _ := doc["add"].(string)
		doc["add"] = newHost
		if ps, ok := doc["ps"].(string); ok {
			if prevAdd != "" && strings.HasSuffix(ps, "-"+prevAdd) {
				doc["ps"] = strings.TrimSuffix(ps, "-"+prevAdd) + "-" + newHost
			} else if oldHost != "" && strings.HasSuffix(ps, "-"+oldHost) {
				doc["ps"] = strings.TrimSuffix(ps, "-"+oldHost) + "-" + newHost
			} else if strings.HasSuffix(ps, "-auto") {
				doc["ps"] = strings.TrimSuffix(ps, "-auto") + "-" + newHost
			}
		}
		updated, err := json.Marshal(doc)
		if err != nil {
			return rawURL
		}
		return "vmess://" + base64.StdEncoding.EncodeToString(updated)
	}

	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return rawURL
	}

	prevHost := u.Hostname()
	port := u.Port()
	if port != "" {
		u.Host = net.JoinHostPort(newHost, port)
	} else {
		u.Host = singbox.FormatHostForURL(newHost)
	}

	if u.Fragment != "" {
		for _, cand := range []string{prevHost, oldHost, "auto"} {
			if cand != "" && strings.HasSuffix(u.Fragment, "-"+cand) {
				u.Fragment = strings.TrimSuffix(u.Fragment, "-"+cand) + "-" + newHost
				break
			}
		}
	}
	return u.String()
}

func shouldOverrideNodeHost(n singbox.Node, source string) bool {
	// Dedicated CDN / WebSocket / ACME domain nodes keep their configured domain.
	if strings.TrimSpace(n.Host) != "" {
		return false
	}
	if source == "custom" {
		return true
	}
	return singbox.IsNonPublicHost(n.Address)
}

func applySubHostToNodes(nodes []singbox.Node, host, source string) []singbox.Node {
	if len(nodes) == 0 || host == "" {
		return nodes
	}
	out := make([]singbox.Node, len(nodes))
	copy(out, nodes)
	for i := range out {
		if !shouldOverrideNodeHost(out[i], source) {
			continue
		}
		oldAddr := out[i].Address
		out[i].Address = host
		if out[i].URL != "" {
			out[i].URL = rewriteShareURLHost(out[i].URL, oldAddr, host)
		}
	}
	return out
}

// handleDetectSubHost is an admin-only endpoint that forces a fresh auto-detection probe
// and returns both the auto-detected public host and the currently effective subscription host.
func (s *Server) handleDetectSubHost(w http.ResponseWriter, r *http.Request) {
	forceRefresh := r.URL.Query().Get("refresh") == "1" || r.URL.Query().Get("refresh") == "true"
	detectedHost, detectedSource := s.detectPublicIP(r.Context(), forceRefresh)
	if detectedHost == "" {
		reqHost := extractHostFromRequest(requestHostHeader(r))
		if reqHost != "" && !singbox.IsNonPublicHost(reqHost) {
			detectedHost = reqHost
			detectedSource = "request"
		}
	}
	effectiveHost, effectiveSource := s.resolveSubHost(r)
	customHost := ""
	if s.cfg != nil {
		customHost = s.cfg.GetSubHost()
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok":                 true,
		"sub_host":           customHost,
		"detected_host":      detectedHost,
		"detected_source":    detectedSource,
		"effective_sub_host": effectiveHost,
		"sub_host_source":    effectiveSource,
	})
}
