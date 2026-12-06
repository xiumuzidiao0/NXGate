package tunnel

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"aimili-vpngate-go/pkg/nodes"
	"aimili-vpngate-go/pkg/stats"
	"aimili-vpngate-go/pkg/storage"
)

type ServiceUnlockStatus = nodes.ServiceUnlockStatus

const (
	StatusUnlocked = nodes.StatusUnlocked
	StatusBlocked  = nodes.StatusBlocked
	StatusUnknown  = nodes.StatusUnknown
)

type UnlockResult = nodes.UnlockResult

type UnlockDetector struct {
	cachePath string
	mu        sync.RWMutex
	cache     map[string]*UnlockResult
	writer    *storage.DebouncedWriter
}

func NewUnlockDetector(dataDir string) *UnlockDetector {
	cachePath := filepath.Join(dataDir, "unlock_cache.json")
	d := &UnlockDetector{
		cachePath: cachePath,
		cache:     make(map[string]*UnlockResult),
	}
	d.writer = storage.NewDebouncedWriter(cachePath, 0600, 0, d.encodeCacheSnapshot)
	d.load()
	return d
}

func (d *UnlockDetector) SetPersistDebounce(delay time.Duration) {
	if d != nil && d.writer != nil {
		d.writer.SetDelay(delay)
	}
}

func (d *UnlockDetector) Flush() error {
	if d == nil || d.writer == nil {
		return nil
	}
	return d.writer.Flush()
}

func (d *UnlockDetector) Close() error {
	if d == nil || d.writer == nil {
		return nil
	}
	return d.writer.Close()
}

func (d *UnlockDetector) encodeCacheSnapshot() ([]byte, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return json.MarshalIndent(d.cache, "", "  ")
}

func (d *UnlockDetector) load() {
	d.mu.Lock()
	defer d.mu.Unlock()

	data, err := os.ReadFile(d.cachePath)
	if err != nil {
		return
	}

	var raw map[string]*UnlockResult
	if err := json.Unmarshal(data, &raw); err == nil {
		now := time.Now()
		cleaned := make(map[string]*UnlockResult)
		for ip, res := range raw {
			// 12-hour TTL
			if res != nil && now.Sub(res.CheckedAt) < 12*time.Hour {
				cleaned[ip] = res
			}
		}
		d.cache = cleaned
	}
}

func (d *UnlockDetector) saveLocked() {
	if d.writer != nil && d.writer.IsDebounced() {
		d.writer.MarkDirty()
		return
	}
	data, err := json.MarshalIndent(d.cache, "", "  ")
	if err != nil {
		return
	}
	if d.writer != nil {
		_ = d.writer.WriteDirect(data)
		return
	}
	_ = storage.WriteFileAtomic(d.cachePath, data, 0600)
}

func (d *UnlockDetector) GetUnlock(ip string) *UnlockResult {
	d.mu.RLock()
	defer d.mu.RUnlock()

	if res, ok := d.cache[ip]; ok && time.Since(res.CheckedAt) < 12*time.Hour {
		cp := *res
		return &cp
	}
	return nil
}

func (d *UnlockDetector) GetAllCached() map[string]*UnlockResult {
	d.mu.RLock()
	defer d.mu.RUnlock()

	res := make(map[string]*UnlockResult, len(d.cache))
	for ip, r := range d.cache {
		cp := *r
		res[ip] = &cp
	}
	return res
}

var openAISupportedCountries = map[string]bool{
	"US": true, "JP": true, "KR": true, "TW": true, "SG": true, "GB": true,
	"DE": true, "FR": true, "CA": true, "AU": true, "NL": true, "IN": true,
	"VN": true, "TH": true, "MY": true, "PH": true, "ID": true, "BR": true,
	"IT": true, "ES": true, "SE": true, "NO": true, "FI": true, "PL": true,
	"CH": true, "AT": true, "BE": true, "DK": true, "NZ": true, "IE": true,
}

var claudeSupportedCountries = map[string]bool{
	"US": true, "JP": true, "KR": true, "TW": true, "SG": true, "GB": true,
	"DE": true, "FR": true, "CA": true, "AU": true, "NL": true, "IN": true,
	"NZ": true, "IE": true, "CH": true, "AT": true, "BE": true, "DK": true,
	"NO": true, "SE": true, "FI": true, "PL": true, "IT": true, "ES": true,
	"BR": true, "IL": true, "AE": true, "ZA": true,
}

// EvaluateNodeUnlock evaluates unlock prediction for a node and caches it
func (d *UnlockDetector) EvaluateNodeUnlock(node *nodes.Node) *UnlockResult {
	if node == nil || node.IP == "" {
		return nil
	}

	d.mu.RLock()
	if cached, ok := d.cache[node.IP]; ok && time.Since(cached.CheckedAt) < 12*time.Hour {
		d.mu.RUnlock()
		node.Unlock = cached
		return cached
	}
	d.mu.RUnlock()

	res := &UnlockResult{
		IP:            node.IP,
		OpenAI:        StatusUnknown,
		Claude:        StatusUnknown,
		Gemini:        StatusUnknown,
		Google:        StatusUnknown,
		Cloudflare:    StatusUnknown,
		Netflix:       StatusUnknown,
		NetflixRegion: node.CountryShort,
		IsProbed:      false,
		CheckedAt:     time.Now(),
	}

	c := strings.ToUpper(strings.TrimSpace(node.CountryShort))
	isOpenAIOk := openAISupportedCountries[c]
	isClaudeOk := claudeSupportedCountries[c]
	isGeminiOk := c != "CN" && c != "HK" && c != "IR" && c != "KP" && c != "RU"
	isGoogleOk := c != "CN" && c != "IR" && c != "KP"
	isCloudflareOk := c != "CN" && c != "IR" && c != "KP"
	isNetflixOk := c != "" && c != "CN"

	if node.LatencyMs > 0 {
		if isCloudflareOk {
			res.Cloudflare = StatusUnlocked
		}
		if node.IPType == "residential" {
			// 住宅宽带初步推测：在官方支持国家内标记为预测可用
			if isOpenAIOk {
				res.OpenAI = StatusUnlocked
			} else {
				res.OpenAI = StatusBlocked
			}

			if isClaudeOk {
				res.Claude = StatusUnlocked
			} else {
				res.Claude = StatusBlocked
			}

			if isGeminiOk {
				res.Gemini = StatusUnlocked
			} else {
				res.Gemini = StatusBlocked
			}

			if isGoogleOk {
				res.Google = StatusUnlocked
			} else {
				res.Google = StatusBlocked
			}

			if isNetflixOk {
				res.Netflix = StatusUnlocked
			} else {
				res.Netflix = StatusBlocked
			}
		} else if node.IPType == "hosting" {
			// 数据中心机房IP
			if isGoogleOk {
				res.Google = StatusUnlocked
			}
			res.Netflix = StatusBlocked
			res.Claude = StatusBlocked
			if isOpenAIOk && node.ReputationScore >= 70 {
				res.OpenAI = StatusUnlocked
			} else {
				res.OpenAI = StatusBlocked
			}
			if isGeminiOk && node.ReputationScore >= 70 {
				res.Gemini = StatusUnlocked
			} else {
				res.Gemini = StatusBlocked
			}
		} else {
			if isOpenAIOk {
				res.OpenAI = StatusUnlocked
			}
			if isClaudeOk {
				res.Claude = StatusUnlocked
			}
			if isGeminiOk {
				res.Gemini = StatusUnlocked
			}
			if isGoogleOk {
				res.Google = StatusUnlocked
			}
			if isNetflixOk {
				res.Netflix = StatusUnlocked
			}
		}
	}

	node.Unlock = res
	return res
}

func newDialerHTTPClient(dialer func(ctx context.Context, network, addr string) (net.Conn, error), timeout time.Duration) *http.Client {
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           dialer,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
		DisableKeepAlives:     true,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
	}
}

func (d *UnlockDetector) ProbeTunnel(ctx context.Context, devName string, ip string) *UnlockResult {
	client := newTunnelHTTPClient(devName, 6*time.Second)
	return d.probeWithClient(ctx, client, devName, ip, func() ThroughputResult {
		return CheckThroughputWithRetry(devName, DefaultThroughputConfig())
	})
}

// ProbeWithDialer performs real physical unlock and throughput testing using a custom dialer (e.g. userland Zero-TUN).
func (d *UnlockDetector) ProbeWithDialer(ctx context.Context, dialer func(ctx context.Context, network, addr string) (net.Conn, error), ip string, label string) *UnlockResult {
	if label == "" {
		label = "userland"
	}
	client := newDialerHTTPClient(dialer, 6*time.Second)
	cfg := ThroughputConfig{
		TestURL:        "https://speed.cloudflare.com/__down?bytes=250000",
		MinBytesPerSec: 50 * 1024,
		Timeout:        5 * time.Second,
		MaxAttempts:    1,
		SampleDuration: 3 * time.Second,
		MinSampleBytes: 30 * 1024,
	}
	return d.probeWithClient(ctx, client, label, ip, func() ThroughputResult {
		return CheckThroughputWithDialer(dialer, cfg)
	})
}

// ProbeTunnelInstance dispatches probe execution to device binding or userland dialer depending on tunnel type.
func (d *UnlockDetector) ProbeTunnelInstance(ctx context.Context, t *Tunnel) *UnlockResult {
	if t == nil {
		return nil
	}
	t.mu.RLock()
	isUserland := t.IsUserland
	dialer := t.Dialer
	devName := t.DevName
	var ip string
	if t.Node != nil {
		ip = t.Node.IP
	}
	t.mu.RUnlock()

	if isUserland && dialer != nil {
		return d.ProbeWithDialer(ctx, dialer, ip, devName)
	}
	return d.ProbeTunnel(ctx, devName, ip)
}

func (d *UnlockDetector) probeWithClient(ctx context.Context, client *http.Client, devLabel string, ip string, throughputFn func() ThroughputResult) *UnlockResult {
	result := &UnlockResult{
		IP:         ip,
		OpenAI:     StatusUnknown,
		Claude:     StatusUnknown,
		Gemini:     StatusUnknown,
		Google:     StatusUnknown,
		Cloudflare: StatusUnknown,
		Netflix:    StatusUnknown,
		IsProbed:   true,
		CheckedAt:  time.Now(),
	}

	var wg sync.WaitGroup
	wg.Add(6)

	// 1. OpenAI / ChatGPT
	go func() {
		defer wg.Done()
		req, err := http.NewRequestWithContext(ctx, "GET", "https://ios.chat.openai.com/public-api/mobile/server_status/v1", nil)
		if err == nil {
			req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X)")
			resp, err := client.Do(req)
			if err == nil {
				defer resp.Body.Close()
				if resp.StatusCode == 200 || resp.StatusCode == 400 || resp.StatusCode == 401 {
					body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
					if !strings.Contains(string(body), "blocked") && !strings.Contains(string(body), "Cloudflare") {
						result.OpenAI = StatusUnlocked
						return
					}
				}
				if resp.StatusCode == 403 {
					result.OpenAI = StatusBlocked
					return
				}
			}
		}

		// Fallback check to cdn-cgi trace
		reqTrace, errTrace := http.NewRequestWithContext(ctx, "GET", "https://chatgpt.com/cdn-cgi/trace", nil)
		if errTrace == nil {
			resp, err := client.Do(reqTrace)
			if err == nil {
				defer resp.Body.Close()
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
				if resp.StatusCode == 200 && strings.Contains(string(body), "loc=") && !strings.Contains(string(body), "loc=CN") && !strings.Contains(string(body), "loc=HK") {
					result.OpenAI = StatusUnlocked
					return
				}
				if resp.StatusCode == 403 {
					result.OpenAI = StatusBlocked
					return
				}
			}
		}
	}()

	// 2. Claude / Anthropic
	go func() {
		defer wg.Done()
		// 优先探测 Anthropic 核心消息路由接口 (Anthropic API / Claude 客户端公共路由)
		// 正常允许访问的非封锁 IP 返回 HTTP 401 并携带 authentication_error
		// 处于封锁地区或硬封禁的 IP 返回 HTTP 403 或 permission_error
		req, err := http.NewRequestWithContext(ctx, "POST", "https://api.anthropic.com/v1/messages", strings.NewReader(`{}`))
		if err == nil {
			req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36")
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("anthropic-version", "2023-06-01")
			req.Header.Set("x-api-key", "ant-api-probe-check")
			resp, err := client.Do(req)
			if err == nil {
				defer resp.Body.Close()
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
				bodyStr := string(body)
				if resp.StatusCode == 401 && strings.Contains(bodyStr, "authentication_error") {
					result.Claude = StatusUnlocked
					return
				}
				if resp.StatusCode == 403 || strings.Contains(bodyStr, "permission_error") || strings.Contains(bodyStr, "not available in your region") {
					result.Claude = StatusBlocked
					return
				}
			}
		}

		// 备用探测：获取 Claude Cloudflare Edge 真实出口归属
		reqTrace, errTrace := http.NewRequestWithContext(ctx, "GET", "https://claude.ai/cdn-cgi/trace", nil)
		if errTrace == nil {
			reqTrace.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
			resp, err := client.Do(reqTrace)
			if err == nil {
				defer resp.Body.Close()
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
				bodyStr := string(body)
				if resp.StatusCode == 200 && strings.Contains(bodyStr, "loc=") {
					for _, line := range strings.Split(bodyStr, "\n") {
						if strings.HasPrefix(line, "loc=") {
							loc := strings.ToUpper(strings.TrimSpace(strings.TrimPrefix(line, "loc=")))
							if claudeSupportedCountries[loc] {
								result.Claude = StatusUnlocked
								return
							} else {
								result.Claude = StatusBlocked
								return
							}
						}
					}
				}
			}
		}

		result.Claude = StatusBlocked
	}()

	// 3. Google Gemini
	go func() {
		defer wg.Done()
		// 探测 Gemini 应用核心端点
		// 正常访问返回 200 并加载 Gemini Web App
		// 区域封锁返回 403 或重定向到不可用页面
		req, err := http.NewRequestWithContext(ctx, "GET", "https://gemini.google.com/app", nil)
		if err == nil {
			req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36")
			req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
			resp, err := client.Do(req)
			if err == nil {
				defer resp.Body.Close()
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
				bodyStr := string(body)

				// HTTP 200 且页面包含 Gemini 应用标识
				if resp.StatusCode == 200 && (strings.Contains(bodyStr, "gemini") || strings.Contains(bodyStr, "bard") || len(bodyStr) > 100) {
					result.Gemini = StatusUnlocked
					return
				}

				// 明确封锁
				if resp.StatusCode == 403 || resp.StatusCode == 429 {
					result.Gemini = StatusBlocked
					return
				}

				// 重定向到不可用页面
				if strings.Contains(bodyStr, "not available") || strings.Contains(bodyStr, "unavailable") {
					result.Gemini = StatusBlocked
					return
				}
			}
		}

		// 备用探测：检查 Google API 端点可用性
		reqAPI, errAPI := http.NewRequestWithContext(ctx, "GET", "https://generativelanguage.googleapis.com/", nil)
		if errAPI == nil {
			resp, err := client.Do(reqAPI)
			if err == nil {
				defer resp.Body.Close()
				// API 端点正常响应（即使是 404）说明网络可达
				if resp.StatusCode >= 200 && resp.StatusCode < 500 {
					result.Gemini = StatusUnlocked
					return
				}
			}
		}

		result.Gemini = StatusBlocked
	}()

	// 4. Google Search (Generate 204)
	go func() {
		defer wg.Done()
		req, err := http.NewRequestWithContext(ctx, "GET", "https://www.google.com/generate_204", nil)
		if err == nil {
			resp, err := client.Do(req)
			if err == nil {
				defer resp.Body.Close()
				if resp.StatusCode == 204 {
					result.Google = StatusUnlocked
				} else if resp.StatusCode == 429 {
					result.Google = StatusBlocked
				}
			}
		}
	}()

	// 5. Netflix
	go func() {
		defer wg.Done()
		req, err := http.NewRequestWithContext(ctx, "GET", "https://www.netflix.com/title/81280792", nil)
		if err == nil {
			req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)")
			resp, err := client.Do(req)
			if err == nil {
				defer resp.Body.Close()
				if resp.StatusCode == 200 {
					result.Netflix = StatusUnlocked
				} else if resp.StatusCode == 403 {
					result.Netflix = StatusBlocked
				}
			}
		}
	}()

	// 6. Cloudflare (Generate 204 / CDN-CGI trace)
	go func() {
		defer wg.Done()
		req, err := http.NewRequestWithContext(ctx, "GET", "https://cp.cloudflare.com/generate_204", nil)
		if err == nil {
			resp, err := client.Do(req)
			if err == nil {
				defer resp.Body.Close()
				if resp.StatusCode == 204 || resp.StatusCode == 200 {
					result.Cloudflare = StatusUnlocked
					return
				}
				if resp.StatusCode == 403 {
					result.Cloudflare = StatusBlocked
					return
				}
			}
		}
		// Fallback check to 1.1.1.1 trace
		reqTrace, errTrace := http.NewRequestWithContext(ctx, "GET", "https://1.1.1.1/cdn-cgi/trace", nil)
		if errTrace == nil {
			resp, err := client.Do(reqTrace)
			if err == nil {
				defer resp.Body.Close()
				if resp.StatusCode == 200 {
					result.Cloudflare = StatusUnlocked
					return
				}
			}
		}
		result.Cloudflare = StatusBlocked
	}()

	wg.Wait()

	// 🔥 Phase 4: Throughput check (freesub inspired)
	// Detect "connected but dead" nodes with zero bandwidth
	var throughputResult ThroughputResult
	if throughputFn != nil {
		throughputResult = throughputFn()
	} else {
		throughputResult = ThroughputResult{Passed: true}
	}
	result.ThroughputPassed = throughputResult.Passed
	result.ThroughputBytesPerSec = throughputResult.BytesPerSecond

	if !throughputResult.Passed {
		stats.LogWarn("UnlockDetector", "[%s:%s] 断流检测失败: %s", devLabel, ip, throughputResult.String())
		// Only downgrade if NO services were successfully unlocked (i.e. truly dead/blocked tunnel)
		if result.OpenAI != StatusUnlocked && result.Claude != StatusUnlocked && result.Gemini != StatusUnlocked && result.Google != StatusUnlocked && result.Cloudflare != StatusUnlocked {
			result.OpenAI = StatusBlocked
			result.Claude = StatusBlocked
			result.Gemini = StatusBlocked
			result.Google = StatusBlocked
			result.Cloudflare = StatusBlocked
			result.Netflix = StatusBlocked
		}
	} else {
		stats.LogInfo("UnlockDetector", "[%s:%s] 吞吐量检测通过: %s", devLabel, ip, throughputResult.String())
	}

	// Update cache with real physical probe result
	d.mu.Lock()
	d.cache[ip] = result
	d.saveLocked()
	d.mu.Unlock()

	stats.LogInfo("UnlockDetector", "[%s:%s] 实测解锁结果: ChatGPT=%s, Claude=%s, Gemini=%s, Google=%s, Cloudflare=%s, Netflix=%s, Throughput=%s",
		devLabel, ip, result.OpenAI, result.Claude, result.Gemini, result.Google, result.Cloudflare, result.Netflix, throughputResult.String())

	return result
}
