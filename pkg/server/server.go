package server

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"aimili-vpngate-go/pkg/config"
	"aimili-vpngate-go/pkg/nodes"
	"aimili-vpngate-go/pkg/notify"
	"aimili-vpngate-go/pkg/proxy"
	"aimili-vpngate-go/pkg/singbox"
	"aimili-vpngate-go/pkg/stats"
	"aimili-vpngate-go/pkg/tunnel"
	"aimili-vpngate-go/pkg/vpn"
	"aimili-vpngate-go/web"
)

type Server struct {
	cfg           *config.Config
	pool          *nodes.NodePool
	vpn           *vpn.Manager
	tunnelPool    *tunnel.Pool
	dynamicMgr    *tunnel.DynamicGroupManager
	portMgr       *proxy.MultiPortManager
	notifier      *notify.TelegramNotifier
	singboxClient *singbox.Client
	httpServer    *http.Server
	sseHub        *SSEHub
	mu            sync.Mutex
	listener      net.Listener

	deepProbeMu    sync.Mutex
	deepProbeJobs  map[string]*NodeDeepProbeJob
	deepProbeOrder []string
	deepProbeSem   chan struct{}

	publicIPMu        sync.Mutex
	publicIPCache     string
	publicIPCachedAt  time.Time
	publicIPInFlight  chan struct{}
	publicIPProbeFunc func(ctx context.Context) string
}

func NewServer(cfg *config.Config, pool *nodes.NodePool, vpnMgr *vpn.Manager, tp *tunnel.Pool, dm *tunnel.DynamicGroupManager, pm *proxy.MultiPortManager, tn *notify.TelegramNotifier) *Server {
	sbClient := singbox.NewClient()
	if cfg != nil {
		sbClient.SetServerAddr(cfg.GetSubHost())
	}
	s := &Server{
		cfg:           cfg,
		pool:          pool,
		vpn:           vpnMgr,
		tunnelPool:    tp,
		dynamicMgr:    dm,
		portMgr:       pm,
		notifier:      tn,
		singboxClient: sbClient,
		deepProbeJobs: make(map[string]*NodeDeepProbeJob),
		deepProbeSem:  make(chan struct{}, 3),
	}
	s.sseHub = NewSSEHub(s)
	return s
}

func (s *Server) Start(ctx context.Context) error {
	mux := http.NewServeMux()

	// API routes
	mux.HandleFunc("GET /api/status", s.handleStatus)
	mux.HandleFunc("GET /api/nodes", s.handleNodes)
	mux.HandleFunc("POST /api/nodes/probe", s.handleProbeNodes)
	mux.HandleFunc("POST /api/nodes/probe/deep", s.handleStartDeepNodeProbe)
	mux.HandleFunc("GET /api/nodes/probe/deep", s.handleGetDeepNodeProbe)
	mux.HandleFunc("POST /api/nodes/probe/deep/cancel", s.handleCancelDeepNodeProbe)
	mux.HandleFunc("POST /api/nodes/favorite", s.handleToggleFavorite)
	mux.HandleFunc("POST /api/connect", s.handleConnect)
	mux.HandleFunc("POST /api/disconnect", s.handleDisconnect)
	mux.HandleFunc("POST /api/refresh", s.handleRefresh)
	mux.HandleFunc("GET /api/blacklist", s.handleBlacklist)
	mux.HandleFunc("POST /api/blacklist/remove", s.handleBlacklistRemove)
	mux.HandleFunc("POST /api/blacklist/clear", s.handleBlacklistClear)
	mux.HandleFunc("POST /api/blacklist/add", s.handleBlacklistAdd)
	mux.HandleFunc("POST /api/blacklist/resurrect", s.handleBlacklistResurrect)
	mux.HandleFunc("GET /api/logs", s.handleLogs)
	mux.HandleFunc("GET /api/settings", s.handleGetSettings)
	mux.HandleFunc("POST /api/settings", s.handleUpdateSettings)
	mux.HandleFunc("GET /api/app/info", s.handleAppInfo)
	mux.HandleFunc("GET /api/app/profile", s.handleAppProfile)
	mux.HandleFunc("GET /api/events", s.sseHub.HandleEvents)
	mux.HandleFunc("GET /metrics", s.handleMetrics)

	// Multi-Tunnel & Multi-Port Matrix APIs
	mux.HandleFunc("GET /api/tunnels", s.handleListTunnels)
	mux.HandleFunc("POST /api/tunnels/start", s.handleStartTunnel)
	mux.HandleFunc("POST /api/tunnels/stop", s.handleStopTunnel)
	mux.HandleFunc("GET /api/proxy/ports", s.handleGetPortRules)
	mux.HandleFunc("POST /api/proxy/ports", s.handleSetPortRules)
	mux.HandleFunc("GET /api/custom-proxies", s.handleGetCustomProxies)
	mux.HandleFunc("POST /api/custom-proxies", s.handleAddCustomProxies)
	mux.HandleFunc("POST /api/custom-proxies/test", s.handleTestCustomProxies)
	mux.HandleFunc("DELETE /api/custom-proxies", s.handleDeleteCustomProxy)

	// Dynamic Auto-Managed Tunnel Groups APIs
	mux.HandleFunc("GET /api/tunnel-groups", s.handleListTunnelGroups)
	mux.HandleFunc("POST /api/tunnel-groups", s.handleSaveTunnelGroup)
	mux.HandleFunc("DELETE /api/tunnel-groups", s.handleDeleteTunnelGroup)
	mux.HandleFunc("POST /api/tunnel-groups/evaluate", s.handleEvaluateTunnelGroups)

	// AI & Streaming Unlock APIs
	mux.HandleFunc("GET /api/unlock", s.handleGetUnlockStatus)
	mux.HandleFunc("POST /api/unlock/probe", s.handleProbeTunnelUnlock)

	// Telegram Integration APIs
	mux.HandleFunc("POST /api/telegram/test", s.handleTelegramTest)

	// sing-box Inbound & Outbound Integration APIs
	mux.HandleFunc("GET /api/singbox/overview", s.handleSingBoxOverview)
	mux.HandleFunc("POST /api/singbox/nodes", s.handleSingBoxAddNode)
	mux.HandleFunc("POST /api/singbox/nodes/outbound", s.handleSingBoxSetOutbound)
	mux.HandleFunc("DELETE /api/singbox/nodes", s.handleSingBoxDeleteNode)
	mux.HandleFunc("GET /api/singbox/subscription-info", s.handleSubscriptionInfo)
	mux.HandleFunc("GET /api/singbox/subscription/detect-host", s.handleDetectSubHost)
	mux.HandleFunc("GET /api/singbox/subscription", s.handleSingBoxGetSub)
	mux.HandleFunc("GET /api/singbox/subscription/raw", s.handleSingBoxRawSub)
	mux.HandleFunc("GET /api/singbox/subscription/clash", s.handleSingBoxClashSub)
	mux.HandleFunc("POST /api/singbox/subscription/age/generate", s.handleAgeGenerate)
	mux.HandleFunc("POST /api/singbox/subscription/age/derive", s.handleAgeDerive)

	// Self-Update & Version Checking APIs
	mux.HandleFunc("GET /api/update/check", s.handleCheckUpdate)
	mux.HandleFunc("POST /api/update/trigger", s.handleTriggerUpdate)
	mux.HandleFunc("GET /api/update/status", s.handleGetUpdateStatus)

	// Full Configuration Backup & Restore APIs
	mux.HandleFunc("GET /api/system/backup/export", s.handleExportBackup)
	mux.HandleFunc("POST /api/system/backup/import", s.handleImportBackup)

	// Static UI file server
	fileServer := http.FileServer(web.GetFileSystem())
	mux.Handle("/", fileServer)

	// Apply Middlewares
	mw := NewMiddleware(s.cfg)
	handler := mw.LimitRequestBody(mux)
	handler = mw.BasicAuth(handler)
	handler = mw.SecretPathGuard(handler)
	handler = mw.SecurityHeaders(handler)

	uiHost, addr := webListenAddress(s.cfg.UIHost, s.cfg.UIPort)
	lc := net.ListenConfig{}
	ln, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		if uiHost == "::" {
			fallbackAddr := net.JoinHostPort("0.0.0.0", fmt.Sprintf("%d", s.cfg.UIPort))
			ln, err = lc.Listen(ctx, "tcp", fallbackAddr)
		}
		if err != nil {
			return fmt.Errorf("web server failed to listen on %s: %w", addr, err)
		}
	}

	s.mu.Lock()
	s.listener = ln
	s.httpServer = &http.Server{
		Handler:           handler,
		ReadTimeout:       30 * time.Second,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
		WriteTimeout:      0, // 0 allows SSE long streaming
	}
	s.mu.Unlock()

	adminURL := config.WebAccessURL(uiHost, ln.Addr().(*net.TCPAddr).Port, s.cfg.UIPath)
	authLabel := s.cfg.UIUsername
	if !s.cfg.IsUIAuthEnabled() {
		authLabel = "已禁用(无鉴权)"
	}
	stats.LogInfo("Server", "Web 控制台已启动，监听: %s，访问入口: %s (用户名: %s；<SERVER-IP> 请替换为可达的服务器地址)", ln.Addr().String(), adminURL, authLabel)
	if s.cfg.IsPublicUnauthenticated() {
		stats.LogWarn("Server", "安全警告: Web 控制台基础鉴权已禁用且监听在公网通配地址 (%s)，建议配合 TLS 反向代理鉴权或将 UI_HOST 设为 127.0.0.1", uiHost)
	} else if !isLoopbackHost(uiHost) && s.cfg.IsUIAuthEnabled() {
		stats.LogWarn("Server", "Web 控制台正在非回环地址上使用明文 HTTP，请务必通过 TLS 反向代理或防火墙限制访问")
	}

	// Start sing-box self-healing watchdog
	watchdog := NewSingBoxWatchdog(s, 60*time.Second)
	watchdog.Start(ctx)

	// Sync sing-box outbound credentials & protocol (upgrade to SOCKS5 dual-stack) shortly after startup
	go func() {
		time.Sleep(3 * time.Second)
		s.syncSingBoxOutboundCredentials(context.Background())
	}()

	// Start 3-hour blacklisted nodes probe & resurrection loop
	s.pool.StartRevivalLoop(ctx)

	// #nosec G118 -- shutdown context must remain valid after the server context is canceled.
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.httpServer.Shutdown(shutdownCtx)
	}()

	if err := s.httpServer.Serve(ln); err != nil && err != http.ErrServerClosed {
		return err
	}

	return nil
}

// webListenAddress shares normalization for the actual socket and warning/display logic.
func webListenAddress(host string, port int) (string, string) {
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if host == "" {
		host = "0.0.0.0"
	}
	return host, net.JoinHostPort(host, fmt.Sprint(port))
}

func isLoopbackHost(host string) bool {
	clean := strings.Trim(strings.TrimSpace(host), "[]")
	if clean == "localhost" {
		return true
	}
	ip := net.ParseIP(clean)
	return ip != nil && ip.IsLoopback()
}
