package proxy

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"aimili-vpngate-go/pkg/config"
	"aimili-vpngate-go/pkg/stats"
	"aimili-vpngate-go/pkg/tunnel"
)

type PortRule struct {
	Port                int        `json:"port"`
	Enabled             bool       `json:"enabled"`
	BoundTunnelIDs      []string   `json:"bound_tunnel_ids"`
	BoundGroupIDs       []string   `json:"bound_group_ids"`                  // Dynamic group IDs
	BoundCustomProxyIDs []string   `json:"bound_custom_proxy_ids,omitempty"` // Custom external proxy IDs
	Policy              PortPolicy `json:"policy"`
	IntervalSeconds     int        `json:"interval_seconds"`
	AuthMode            string     `json:"auth_mode"` // "random", "custom", "none" (legacy "default_web")
	AuthUser            string     `json:"auth_user"`
	AuthPass            string     `json:"auth_pass"`
}

type PortListener struct {
	rule               PortRule
	cfg                *config.Config
	host               string
	scheduler          TunnelSelector
	customProxyMgr     *CustomProxyManager
	egressRegistry     *EgressRegistry
	customRRCounter    atomic.Uint64
	userlandDialer     func(ctx context.Context, network, addr string) (net.Conn, error)
	userlandPacketConn func() (net.PacketConn, error)
	listener           net.Listener
	sem                chan struct{}
	cancel             context.CancelFunc
	mu                 sync.Mutex
	closed             bool
}

func NewPortListener(rule PortRule, cfg *config.Config, scheduler TunnelSelector) *PortListener {
	maxConn := cfg.ProxyMaxConnections
	if maxConn <= 0 {
		maxConn = 512
	}
	host := strings.TrimSpace(cfg.ProxyHost)
	if host == "" {
		host = "127.0.0.1"
	}
	host = strings.Trim(host, "[]")

	return &PortListener{
		rule:      rule,
		cfg:       cfg,
		host:      host,
		scheduler: scheduler,
		sem:       make(chan struct{}, maxConn),
	}
}

func (l *PortListener) SetCustomProxyManager(m *CustomProxyManager) {
	l.customProxyMgr = m
}

func (l *PortListener) SetEgressRegistry(r *EgressRegistry) {
	l.egressRegistry = r
}

func (l *PortListener) SetUserlandDialer(dialer func(ctx context.Context, network, addr string) (net.Conn, error)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.userlandDialer = dialer
}

func (l *PortListener) SetUserlandPacketConn(packetConn func() (net.PacketConn, error)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.userlandPacketConn = packetConn
}

func (l *PortListener) getAuthenticator() *Authenticator {
	mode := l.rule.AuthMode
	if mode == "none" {
		return NewAuthenticator("", "") // Disabled
	}
	if mode == "custom" {
		a := NewAuthenticator(l.rule.AuthUser, l.rule.AuthPass)
		if !a.IsEnabled() {
			return &Authenticator{enabled: true, denyAll: true}
		}
		return a
	}
	// "random" (and legacy "default_web"): use independent persistent random proxy credentials
	user, pass := l.cfg.GetProxyCredentials()
	return NewAuthenticator(user, pass)
}

func (l *PortListener) Start(ctx context.Context) error {
	listenCtx, cancel := context.WithCancel(ctx)
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		cancel()
		return nil
	}
	l.cancel = cancel
	l.mu.Unlock()

	addr := net.JoinHostPort(l.host, strconv.Itoa(l.rule.Port))
	lc := net.ListenConfig{}
	ln, err := lc.Listen(listenCtx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("端口 %d 监听失败: %w", l.rule.Port, err)
	}

	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		_ = ln.Close()
		return nil
	}
	l.listener = ln
	l.mu.Unlock()

	stats.LogInfo("Proxy", "代理端口 [%d] 已就绪监听于 %s (策略: %s, 绑定隧道数: %d)",
		l.rule.Port, ln.Addr(), l.rule.Policy, len(l.rule.BoundTunnelIDs))

	go func() {
		<-listenCtx.Done()
		l.Close()
	}()

	for {
		client, err := ln.Accept()
		if err != nil {
			l.mu.Lock()
			isClosed := l.closed
			l.mu.Unlock()
			if isClosed {
				return nil
			}
			stats.LogWarn("Proxy", "端口 %d 接收连接异常: %v", l.rule.Port, err)
			continue
		}

		if tc, ok := client.(*net.TCPConn); ok {
			_ = tc.SetNoDelay(true)
		}
		_ = client.SetDeadline(time.Now().Add(30 * time.Second))

		if !l.cfg.TryAcquireProxyConnection() {
			_ = client.Close()
			continue
		}
		select {
		case l.sem <- struct{}{}:
			stats.GetTrafficTracker().IncConn()
			go func(c net.Conn) {
				defer func() {
					l.cfg.ReleaseProxyConnection()
					<-l.sem
					stats.GetTrafficTracker().DecConn()
				}()
				l.dispatch(c)
			}(client)
		default:
			l.cfg.ReleaseProxyConnection()
			stats.LogWarn("Proxy", "端口 %d 并发超限，丢弃连接: %s", l.rule.Port, client.RemoteAddr())
			_ = client.Close()
		}
	}
}

func (l *PortListener) dispatch(client net.Conn) {
	defer client.Close()
	br := acquireBufioReader(client)

	firstByte, err := br.Peek(1)
	if err != nil {
		releaseBufioReader(br)
		_ = client.Close()
		return
	}
	bConn := &bufferedConn{
		Conn: client,
		br:   br,
	}
	defer func() {
		if bConn.br != nil {
			releaseBufioReader(bConn.br)
			bConn.br = nil
		}
	}()

	auth := l.getAuthenticator()

	var dialer func(ctx context.Context, network, addr string) (net.Conn, error)
	devName := ""
	var selectedTun *tunnel.Tunnel

	// 1. Check if this port rule is bound to custom proxies via unified EgressRegistry
	if len(l.rule.BoundCustomProxyIDs) > 0 {
		var candidates []EgressEndpoint
		if l.egressRegistry != nil {
			candidates = l.egressRegistry.ResolveByIDs("custom_proxy", l.rule.BoundCustomProxyIDs)
		} else if l.customProxyMgr != nil {
			tmpReg := NewEgressRegistry()
			tmpReg.Register(NewCustomProxyProvider(l.customProxyMgr))
			candidates = tmpReg.ResolveByIDs("custom_proxy", l.rule.BoundCustomProxyIDs)
		}
		if len(candidates) > 0 {
			ordered := OrderEndpoints(candidates, l.rule.Policy, &l.customRRCounter)
			dialer = DialEndpointsWithFailover(ordered, 3)
		}
	}

	// 2. Resolve tunnel from scheduler if custom proxy was not used
	var userlandPacketConn func() (net.PacketConn, error)
	if dialer == nil && len(l.rule.BoundCustomProxyIDs) == 0 && l.scheduler != nil {
		if tun := l.scheduler.SelectTunnel(l.rule.Port, l.rule.BoundTunnelIDs, l.rule.BoundGroupIDs, l.rule.Policy, l.rule.IntervalSeconds); tun != nil {
			selectedTun = tun
			devName = tun.DevName
			if tun.OpenPacketConn != nil {
				userlandPacketConn = tun.OpenPacketConn
			}
			dialer = l.dialScheduledWithFailover(tun)
		}
	}

	// 3. Fall back to primary userland dialer if neither tunnel nor custom proxy was selected
	if dialer == nil && selectedTun == nil && len(l.rule.BoundCustomProxyIDs) == 0 &&
		(len(l.rule.BoundTunnelIDs) == 0 && len(l.rule.BoundGroupIDs) == 0 || ContainsSystemPrimaryGroup(l.rule.BoundTunnelIDs, l.rule.BoundGroupIDs)) {
		l.mu.Lock()
		uDialer := l.userlandDialer
		uPacketConn := l.userlandPacketConn
		l.mu.Unlock()
		if uDialer != nil {
			dialer = uDialer
		}
		if userlandPacketConn == nil && uPacketConn != nil {
			userlandPacketConn = uPacketConn
		}
	}

	// Pass nil tunnel because dialScheduledWithFailover already records per-tunnel success/failure.
	if firstByte[0] == socks5Version {
		_ = handleSocks5(bConn, auth, devName, nil, dialer, userlandPacketConn)
	} else {
		_ = handleHTTP(bConn, br, auth, devName, nil, dialer)
	}
}

type excludingTunnelSelector interface {
	SelectTunnelExcluding(port int, boundIDs []string, boundGroupIDs []string, policy PortPolicy, intervalSec int, exclude map[string]bool) *tunnel.Tunnel
}

func dialTunnelTarget(ctx context.Context, tun *tunnel.Tunnel, network, addr string) (net.Conn, error) {
	if tun == nil {
		return nil, fmt.Errorf("no tunnel selected")
	}
	if tun.Dialer != nil {
		return tun.Dialer(ctx, network, addr)
	}
	if tun.IsUserland {
		return nil, fmt.Errorf("userland tunnel %s has no dialer", tun.ID)
	}
	return dialUpstream(addr, tun.DevName, 10*time.Second)
}

func (l *PortListener) dialScheduledWithFailover(first *tunnel.Tunnel) func(context.Context, string, string) (net.Conn, error) {
	exSelector, _ := l.scheduler.(excludingTunnelSelector)
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		tried := make(map[string]bool, 3)
		cur := first
		var lastErr error
		for attempt := 0; attempt < 3 && cur != nil; attempt++ {
			tried[cur.ID] = true
			conn, err := dialTunnelTarget(ctx, cur, network, addr)
			if err == nil {
				cur.RecordSuccess()
				return conn, nil
			}
			lastErr = err
			cur.RecordFailure()
			if cur.IsUserland && !cur.IsHealthy() {
				cur.TripCircuitBreaker(60 * time.Second)
			}
			if exSelector == nil || ctx.Err() != nil {
				break
			}
			cur = exSelector.SelectTunnelExcluding(l.rule.Port, l.rule.BoundTunnelIDs, l.rule.BoundGroupIDs, l.rule.Policy, l.rule.IntervalSeconds, tried)
		}
		if lastErr != nil {
			stats.LogWarn("Proxy", "端口 %d 转发 %s 失败: %v", l.rule.Port, addr, lastErr)
		}
		return nil, lastErr
	}
}

func (l *PortListener) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()

	if !l.closed {
		l.closed = true
		if l.cancel != nil {
			l.cancel()
		}
		if l.listener != nil {
			_ = l.listener.Close()
		}
		stats.LogInfo("Proxy", "代理端口 [%d] 已停止监听", l.rule.Port)
	}
}
