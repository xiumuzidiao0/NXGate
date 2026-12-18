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

// detectPublicIP resolves the host's public IP with IPv4 preference:
// 1. Local non-virtual interface public IPv4 (zero network call).
// 2. Cached external IP echo probe (coalesced across concurrent callers) for NAT IPv4.
// 3. Local non-virtual interface global IPv6 fallback (IPv6-only hosts).
func (s *Server) detectPublicIP(ctx context.Context, forceRefresh bool) (string, string) {
	if ifaceIPv4 := singbox.DetectPublicInterfaceIPv4(); ifaceIPv4 != "" {
		return ifaceIPv4, "auto_interface"
	}

	if ctx == nil {
		ctx = context.Background()
	}

	for {
		now := time.Now()
		s.publicIPMu.Lock()
		if !forceRefresh && !s.publicIPCachedAt.IsZero() {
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
				if ifaceIPv6 := singbox.DetectPublicInterfaceIPv6(); ifaceIPv6 != "" {
					return ifaceIPv6, "auto_interface"
				}
				return "", ""
			}
		}
		if waitCh := s.publicIPInFlight; waitCh != nil {
			s.publicIPMu.Unlock()
			select {
			case <-waitCh:
				forceRefresh = false
				continue
			case <-ctx.Done():
				if ifaceIPv6 := singbox.DetectPublicInterfaceIPv6(); ifaceIPv6 != "" {
					return ifaceIPv6, "auto_interface"
				}
				return "", ""
			}
		}
		doneCh := make(chan struct{})
		s.publicIPInFlight = doneCh
		probeFn := s.publicIPProbeFunc
		s.publicIPMu.Unlock()

		probeBudget := time.Duration(len(publicIPEchoEndpoints))*publicIPProbeTimeout + 500*time.Millisecond
		probeCtx, cancel := context.WithTimeout(ctx, probeBudget)
		if probeFn == nil {
			probeFn = defaultProbePublicIP
		}
		detected := strings.TrimSpace(probeFn(probeCtx))
		cancel()

		if ip := net.ParseIP(detected); ip != nil && !singbox.IsNonPublicIP(ip) {
			detected = ip.String()
		} else {
			detected = ""
		}

		s.publicIPMu.Lock()
		s.publicIPCache = detected
		s.publicIPCachedAt = time.Now()
		s.publicIPInFlight = nil
		close(doneCh)
		s.publicIPMu.Unlock()

		if detected != "" {
			return detected, "auto_public"
		}
		if ifaceIPv6 := singbox.DetectPublicInterfaceIPv6(); ifaceIPv6 != "" {
			return ifaceIPv6, "auto_interface"
		}
		return "", ""
	}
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
		var decoded []byte
		var err error
		for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
			decoded, err = enc.DecodeString(payload)
			if err == nil {
				break
			}
		}
		if err != nil {
			return rawURL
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

	if u.RawQuery != "" && strings.Contains(u.RawQuery, "sni=auto") {
		q := u.Query()
		if strings.EqualFold(q.Get("sni"), "auto") {
			q.Set("sni", newHost)
			u.RawQuery = q.Encode()
		}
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
