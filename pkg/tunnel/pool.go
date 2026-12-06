package tunnel

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"aimili-vpngate-go/pkg/config"
	"aimili-vpngate-go/pkg/nodes"
	"aimili-vpngate-go/pkg/sstp"
	"aimili-vpngate-go/pkg/stats"
)

type Pool struct {
	cfg             *config.Config
	mu              sync.RWMutex
	tunnels         map[string]*Tunnel
	usedDevs        map[int]bool
	nodePool        *nodes.NodePool
	unlockDetector  *UnlockDetector
	nextIDSeq       int
	sstpProbeDialer func(ctx context.Context, node *nodes.Node) (func(context.Context, string, string) (net.Conn, error), interface{ Close() error }, int, error)
}

var rpFilterState = struct {
	sync.Mutex
	allOriginal string
	iface       map[string]string
}{
	iface: make(map[string]string),
}

func NewPool(cfg *config.Config, np *nodes.NodePool) *Pool {
	return &Pool{
		cfg:            cfg,
		tunnels:        make(map[string]*Tunnel),
		usedDevs:       make(map[int]bool),
		nodePool:       np,
		unlockDetector: NewUnlockDetector(cfg.DataDir),
	}
}

func (p *Pool) UnlockDetector() *UnlockDetector {
	return p.unlockDetector
}

// CanUseKernelTUN reports whether this host can establish kernel OpenVPN TUN tunnels.
func (p *Pool) CanUseKernelTUN() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	info, err := os.Stat("/dev/net/tun")
	if err != nil || info.Mode()&os.ModeDevice == 0 {
		return false
	}
	openvpnCmd := "openvpn"
	if p != nil && p.cfg != nil && p.cfg.OpenVPNCommand != "" {
		openvpnCmd = p.cfg.OpenVPNCommand
	}
	_, err = exec.LookPath(openvpnCmd)
	return err == nil
}

func (p *Pool) allocConcurrentDevIndexLocked() int {
	// Concurrent and dynamic tunnels strictly allocate from 1 to 63,
	// keeping 0 exclusively reserved for the primary connection.
	for i := 1; i < 64; i++ {
		if !p.usedDevs[i] {
			p.usedDevs[i] = true
			return i
		}
	}
	return -1
}

func (p *Pool) freeDevIndexLocked(idx int) {
	delete(p.usedDevs, idx)
}

const (
	// PrimaryUserlandTunnelID is the fixed pool ID assigned to the primary Zero-TUN SSTP tunnel (DevIndex 0).
	PrimaryUserlandTunnelID = "primary-userland"
)

// RegisterPrimaryUserlandTunnel registers the primary Zero-TUN SSTP session into
// tunnel.Pool at DevIndex 0 so port schedulers, /api/tunnels, Prometheus metrics,
// Telegram commands, unlock probes, and circuit breakers see one unified tunnel.
func (p *Pool) RegisterPrimaryUserlandTunnel(node *nodes.Node, st *sstp.Tunnel) (*Tunnel, error) {
	if node == nil || st == nil {
		return nil, fmt.Errorf("missing node or sstp tunnel")
	}
	devName := fmt.Sprintf("sstp-%d", st.Port())
	msg := fmt.Sprintf("系统主连网关 (用户态免TUN直连, 虚拟 IP: %s, 端口: %d)", st.AssignedIP(), st.Port())
	return p.registerPrimaryUserlandEntry(node, devName, msg, st.Dial, st.OpenPacketConn, st, st.Done())
}

func (p *Pool) registerPrimaryUserlandEntry(
	node *nodes.Node,
	devName string,
	msg string,
	dialer func(context.Context, string, string) (net.Conn, error),
	openPacketConn func() (net.PacketConn, error),
	closer interface{ Close() error },
	sessionDone <-chan struct{},
) (*Tunnel, error) {
	if node == nil {
		return nil, fmt.Errorf("missing node")
	}

	p.mu.Lock()

	// Stop any previous tunnel occupying DevIndex 0.
	var prevPrimaryID string
	for id, t := range p.tunnels {
		if t.DevIndex == 0 {
			prevPrimaryID = id
			break
		}
	}
	if prevPrimaryID != "" {
		p.mu.Unlock()
		_ = p.StopTunnel(prevPrimaryID)
		p.mu.Lock()
	}

	// Stop any concurrent tunnel (DevIndex > 0) already targeting this node so it promotes cleanly.
	var concurrentID string
	for id, t := range p.tunnels {
		if t.Node != nil && t.Node.ID == node.ID {
			concurrentID = id
			break
		}
	}
	if concurrentID != "" {
		p.mu.Unlock()
		_ = p.StopTunnel(concurrentID)
		p.mu.Lock()
	}

	p.usedDevs[0] = true

	initialLatency := 0
	if node.LatencyMs > 0 {
		initialLatency = node.LatencyMs
	} else if node.Ping > 0 {
		initialLatency = node.Ping
	}

	var unlockRes *UnlockResult
	if p.unlockDetector != nil {
		unlockRes = p.unlockDetector.GetUnlock(node.IP)
	}
	if unlockRes == nil && node.Unlock != nil {
		cp := *node.Unlock
		unlockRes = &cp
	}

	tun := &Tunnel{
		ID:             PrimaryUserlandTunnelID,
		DevName:        devName,
		DevIndex:       0,
		Node:           node,
		Status:         StatusConnected,
		Message:        msg,
		ConnectedAt:    time.Now(),
		LatencyMs:      initialLatency,
		IsUserland:     true,
		Unlock:         unlockRes,
		Dialer:         dialer,
		OpenPacketConn: openPacketConn,
		Closer:         closer,
		done:           make(chan struct{}),
	}
	p.tunnels[PrimaryUserlandTunnelID] = tun
	p.mu.Unlock()

	stats.LogInfo("TunnelPool", "用户态免 TUN 主隧道 [%s] (%s) 已注册至统一池 (节点: %s)", PrimaryUserlandTunnelID, devName, node.ID)

	if sessionDone != nil {
		go func() {
			select {
			case <-sessionDone:
			case <-tun.done:
				return
			}

			tun.mu.Lock()
			wasStopped := tun.Status == StatusStopped
			connectedAt := tun.ConnectedAt
			tunNode := tun.Node
			if tun.Status == StatusConnecting || tun.Status == StatusConnected {
				tun.Status = StatusFailed
				tun.Message = "用户态主隧道连接已断开"
			}
			tun.mu.Unlock()

			if p.nodePool != nil && tunNode != nil && !connectedAt.IsZero() {
				uptimeSec := int64(time.Since(connectedAt).Seconds())
				if rep := p.nodePool.Reputation(); rep != nil {
					rep.RecordUptime(tunNode.IP, tunNode.ID, uptimeSec)
					if uptimeSec < 180 && !wasStopped {
						rep.RecordFail(tunNode.IP, tunNode.ID, true)
					}
				}
			}

			p.cleanupTunnel(tun, PrimaryUserlandTunnelID)
		}()
	}

	return tun, nil
}

// StartPrimaryTunnel starts or replaces the dedicated Primary Connection tunnel, strictly bound to devIndex 0 (tun0).
func (p *Pool) StartPrimaryTunnel(node *nodes.Node) (*Tunnel, error) {
	p.mu.Lock()

	// 1. If this node is already running on the primary tunnel (tun0), return it
	for _, t := range p.tunnels {
		if t.Node != nil && t.Node.ID == node.ID && t.DevIndex == 0 {
			status := t.GetStatus()
			if status == StatusConnected || status == StatusConnecting {
				p.mu.Unlock()
				return t, nil
			}
		}
	}

	// 2. If any previous tunnel is occupying tun0 (devIndex 0), stop it first
	var prevPrimaryID string
	for id, t := range p.tunnels {
		if t.DevIndex == 0 {
			prevPrimaryID = id
			break
		}
	}
	if prevPrimaryID != "" {
		p.mu.Unlock()
		_ = p.StopTunnel(prevPrimaryID)
		p.mu.Lock()
	}

	// 3. If this node is already running on a concurrent devIndex (> 0), stop that concurrent tunnel
	// so it can be promoted to primary tun0
	var concurrentID string
	for id, t := range p.tunnels {
		if t.Node != nil && t.Node.ID == node.ID {
			concurrentID = id
			break
		}
	}
	if concurrentID != "" {
		p.mu.Unlock()
		_ = p.StopTunnel(concurrentID)
		p.mu.Lock()
	}

	p.usedDevs[0] = true
	return p.startTunnelInternalLocked(node, 0, false)
}

// StartTunnel starts a concurrent or dynamic group tunnel, strictly allocating from devIndex 1 upwards (tun1, tun2...).
func (p *Pool) StartTunnel(node *nodes.Node) (*Tunnel, error) {
	p.mu.Lock()

	// Check if already connecting or connected to this node (ignore ephemeral probe tunnels)
	for _, t := range p.tunnels {
		if t.IsProbe {
			continue
		}
		status := t.GetStatus()
		if t.Node != nil && t.Node.ID == node.ID && (status == StatusConnected || status == StatusConnecting) {
			p.mu.Unlock()
			return t, fmt.Errorf("节点 %s 已经在运行中 (设备: %s)", node.ID, t.DevName)
		}
	}

	devIdx := p.allocConcurrentDevIndexLocked()
	if devIdx < 0 {
		p.mu.Unlock()
		return nil, fmt.Errorf("并发隧道已达上限 (最多63个并发出口)")
	}

	return p.startTunnelInternalLocked(node, devIdx, false)
}

// startProbeTunnel launches an ephemeral OpenVPN tunnel excluded from ListTunnels,
// GetHealthyTunnels, and automatic blacklisting on probe failure.
func (p *Pool) startProbeTunnel(node *nodes.Node) (*Tunnel, error) {
	p.mu.Lock()
	devIdx := p.allocConcurrentDevIndexLocked()
	if devIdx < 0 {
		p.mu.Unlock()
		return nil, fmt.Errorf("并发隧道已达上限 (最多63个并发出口)")
	}
	return p.startTunnelInternalLocked(node, devIdx, true)
}

// StartUserlandTunnel starts a pure userland SSTP (Zero-TUN) tunnel without creating any Linux kernel TUN devices.
func (p *Pool) StartUserlandTunnel(node *nodes.Node) (*Tunnel, error) {
	p.mu.Lock()

	// Check if already connecting or connected to this node (ignore ephemeral probe tunnels)
	for _, t := range p.tunnels {
		if t.IsProbe {
			continue
		}
		status := t.GetStatus()
		if t.Node != nil && t.Node.ID == node.ID && (status == StatusConnected || status == StatusConnecting) {
			p.mu.Unlock()
			return t, fmt.Errorf("节点 %s 已经在运行中 (设备: %s)", node.ID, t.DevName)
		}
	}

	devIdx := p.allocConcurrentDevIndexLocked()
	if devIdx < 0 {
		p.mu.Unlock()
		return nil, fmt.Errorf("并发出口已达上限 (最多63个并发出口)")
	}

	p.nextIDSeq++
	tunnelID := fmt.Sprintf("tun-%d", p.nextIDSeq)
	devName := fmt.Sprintf("sstp%d", devIdx)

	initialLatency := 0
	if node != nil {
		if node.LatencyMs > 0 {
			initialLatency = node.LatencyMs
		} else if node.Ping > 0 {
			initialLatency = node.Ping
		}
	}

	dialCtx, dialCancel := context.WithTimeout(context.Background(), 25*time.Second)
	tun := &Tunnel{
		ID:         tunnelID,
		DevName:    devName,
		DevIndex:   devIdx,
		Node:       node,
		Status:     StatusConnecting,
		Message:    "正在通过用户态免 TUN (SSTP 443) 建立直连...",
		LatencyMs:  initialLatency,
		IsUserland: true,
		cancelFunc: dialCancel,
		done:       make(chan struct{}),
	}
	p.tunnels[tunnelID] = tun
	p.mu.Unlock()

	go func() {
		defer dialCancel()

		st, err := sstp.ConnectNodeWithPreferred(dialCtx, node.IP, node.SSTPPort, node.Port, node.Proto, "vpn", "vpn")
		if err != nil {
			tun.mu.Lock()
			tun.Status = StatusFailed
			tun.Message = fmt.Sprintf("SSTP 免TUN连接失败: %v", err)
			tun.mu.Unlock()
			stats.LogWarn("TunnelPool", "用户态免 TUN 直连失败 [%s]: %v", node.IP, err)
			p.cleanupTunnel(tun, tunnelID)
			return
		}
		if node != nil {
			node.SSTPPort = st.Port()
		}

		tun.mu.Lock()
		if tun.Status == StatusStopped {
			tun.mu.Unlock()
			_ = st.Close()
			p.cleanupTunnel(tun, tunnelID)
			return
		}
		tun.Status = StatusConnected
		tun.ConnectedAt = time.Now()
		tun.Message = fmt.Sprintf("用户态免 TUN 已就绪 (虚拟 IP: %s, 端口: %d)", st.AssignedIP(), st.Port())
		tun.Dialer = st.Dial
		tun.OpenPacketConn = st.OpenPacketConn
		tun.Closer = st
		tun.mu.Unlock()

		stats.LogInfo("TunnelPool", "用户态免 TUN 隧道 [%s] (%s) 已连接就绪 (端口: %d)", tunnelID, devName, st.Port())

		// Watch the underlying SSTP session so disconnects transition status and reap the slot.
		<-st.Done()

		tun.mu.Lock()
		statusBefore := tun.Status
		wasStopped := statusBefore == StatusStopped
		connectedAt := tun.ConnectedAt
		tunNode := tun.Node
		if tun.Status == StatusConnecting || tun.Status == StatusConnected {
			tun.Status = StatusFailed
			tun.Message = "用户态隧道连接已断开"
		}
		tun.mu.Unlock()

		if p.nodePool != nil && tunNode != nil && !connectedAt.IsZero() {
			uptimeSec := int64(time.Since(connectedAt).Seconds())
			if rep := p.nodePool.Reputation(); rep != nil {
				rep.RecordUptime(tunNode.IP, tunNode.ID, uptimeSec)
				if uptimeSec < 180 && !wasStopped {
					rep.RecordFail(tunNode.IP, tunNode.ID, true)
				}
			}
		}

		p.cleanupTunnel(tun, tunnelID)
	}()

	return tun, nil
}

func (p *Pool) startTunnelInternalLocked(node *nodes.Node, devIdx int, isProbe bool) (*Tunnel, error) {
	p.nextIDSeq++
	tunnelID := fmt.Sprintf("tun-%d", p.nextIDSeq)
	devName := fmt.Sprintf("tun%d", devIdx)

	initialLatency := 0
	if node != nil {
		if node.LatencyMs > 0 {
			initialLatency = node.LatencyMs
		} else if node.Ping > 0 {
			initialLatency = node.Ping
		}
	}

	t := &Tunnel{
		ID:        tunnelID,
		DevName:   devName,
		DevIndex:  devIdx,
		Node:      node,
		Status:    StatusConnecting,
		Message:   fmt.Sprintf("正在发起对节点 %s 的连接...", node.ID),
		LatencyMs: initialLatency,
		IsProbe:   isProbe,
		done:      make(chan struct{}),
	}
	p.tunnels[tunnelID] = t
	p.mu.Unlock()

	t.mu.Lock()
	if t.Status == StatusStopped {
		t.mu.Unlock()
		return nil, fmt.Errorf("隧道 %s 在启动阶段被停止", tunnelID)
	}
	stats.LogInfo("TunnelPool", "开始创建新隧道 [%s] -> 设备 %s -> 节点: %s (%s)",
		tunnelID, devName, node.ID, node.CountryShort)

	// Prepare config & credentials
	dir := filepath.Join(p.cfg.DataDir, "tunnels")
	_ = os.MkdirAll(dir, 0700)

	authPath := filepath.Join(dir, fmt.Sprintf("%s_auth.txt", tunnelID))
	authData := fmt.Sprintf("%s\n%s\n", p.cfg.OpenVPNAuthUser, p.cfg.OpenVPNAuthPass)
	if err := os.WriteFile(authPath, []byte(authData), 0600); err != nil {
		t.mu.Unlock()
		p.cleanupTunnel(t, tunnelID)
		return nil, fmt.Errorf("写入认证文件失败: %w", err)
	}

	if strings.TrimSpace(node.ConfigData) == "" {
		t.mu.Unlock()
		p.cleanupTunnel(t, tunnelID)
		return nil, fmt.Errorf("节点 %s 缺少有效 OpenVPN 配置文件数据", node.ID)
	}

	confPath := filepath.Join(dir, fmt.Sprintf("%s.ovpn", tunnelID))
	modified := prepareSafeOpenVPNConfig(node.ConfigData, authPath, devName, node)

	if err := os.WriteFile(confPath, []byte(strings.Join(modified, "\n")), 0600); err != nil {
		t.mu.Unlock()
		p.cleanupTunnel(t, tunnelID)
		return nil, fmt.Errorf("写入配置文件失败: %w", err)
	}

	t.authPath = authPath
	t.confPath = confPath

	ctx, cancel := context.WithCancel(context.Background())
	t.cancelFunc = cancel

	// #nosec G204 -- no shell is used; the executable is operator-configured and the config path is generated internally.
	cmd := exec.CommandContext(ctx, p.cfg.OpenVPNCommand, "--config", confPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.mu.Unlock()
		p.cleanupTunnel(t, tunnelID)
		return nil, err
	}
	cmd.Stderr = cmd.Stdout

	if err := cmd.Start(); err != nil {
		t.mu.Unlock()
		p.cleanupTunnel(t, tunnelID)
		return nil, fmt.Errorf("启动 OpenVPN 进程失败: %w", err)
	}
	t.cmd = cmd
	t.monitored = true
	t.mu.Unlock()

	// Monitor subprocess
	go func() {
		defer func() {
			t.mu.Lock()
			statusBefore := t.Status
			wasConnected := statusBefore == StatusConnected
			wasStopped := statusBefore == StatusStopped
			connectedAt := t.ConnectedAt
			message := t.Message
			if t.Status == StatusConnecting || t.Status == StatusConnected {
				t.Status = StatusFailed
				t.Message = "进程退出"
			}
			node := t.Node
			t.mu.Unlock()

			if p.nodePool != nil && node != nil && !isProbe {
				if wasConnected || !connectedAt.IsZero() {
					uptimeSec := int64(time.Since(connectedAt).Seconds())
					if p.nodePool.Reputation() != nil {
						p.nodePool.Reputation().RecordUptime(node.IP, node.ID, uptimeSec)
						if uptimeSec < 180 {
							p.nodePool.Reputation().RecordFail(node.IP, node.ID, true)
						}
					}
				} else if !wasStopped {
					if p.nodePool.Reputation() != nil {
						p.nodePool.Reputation().RecordFail(node.IP, node.ID, false)
					}
					reason := "握手未完成或连接被重置"
					if strings.Contains(message, "AUTH_FAILED") {
						reason = "身份认证失败被拒绝"
					} else if strings.Contains(message, "TLS Error") || strings.Contains(message, "Connection reset") {
						reason = "连接被对端重置或TLS协商失败"
					}
					if p.nodePool.Blacklist() != nil {
						p.nodePool.Blacklist().Mark(node, reason, 900*time.Second)
					}
				}
			}

			_ = cmd.Wait()

			p.cleanupTunnel(t, tunnelID)
			stats.LogInfo("TunnelPool", "隧道 [%s] (%s) 进程已终止，已回收虚拟网卡和设备槽位", tunnelID, devName)
		}()

		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			line := scanner.Text()
			stats.LogInfo(fmt.Sprintf("VPN:%s", devName), "%s", line)

			if strings.Contains(line, "Initialization Sequence Completed") {
				if err := setupTunnelInterface(devName, devIdx); err != nil {
					stats.LogError("TunnelPool", "隧道 [%s] (%s) 路由初始化失败: %v", tunnelID, devName, err)
					t.mu.Lock()
					if t.Status != StatusStopped {
						t.Status = StatusFailed
						t.Message = fmt.Sprintf("路由初始化失败: %v", err)
					}
					if t.cancelFunc != nil {
						t.cancelFunc()
					}
					t.mu.Unlock()
					return
				}

				t.mu.Lock()
				t.interfaceReady = true
				if t.Status == StatusStopped {
					t.mu.Unlock()
					return
				}
				t.Status = StatusConnected
				t.ConnectedAt = time.Now()
				t.Message = "已连接并就绪"
				t.mu.Unlock()

				stats.LogInfo("TunnelPool", "隧道 [%s] (%s) 已成功连通并就绪路由！", tunnelID, devName)

				if !isProbe {
					if p.nodePool != nil && t.Node != nil {
						p.nodePool.RecordSuccess(t.Node.ID)
						if p.nodePool.Reputation() != nil {
							p.nodePool.Reputation().RecordSuccess(t.Node.IP, t.Node.ID)
						}
					}
					go p.probeUnlock(tunnelID)
				}
			} else if strings.Contains(line, "AUTH_FAILED") {
				t.mu.Lock()
				t.Status = StatusFailed
				t.Message = "身份认证失败"
				t.mu.Unlock()
			} else if strings.Contains(line, "TLS Error") || strings.Contains(line, "Connection reset by peer") {
				t.mu.Lock()
				t.Message = line
				t.mu.Unlock()
			}
		}
	}()

	// Handshake watchdog: if connecting for > 25s without completing, terminate and recycle
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(25 * time.Second):
			t.mu.RLock()
			st := t.Status
			t.mu.RUnlock()
			if st == StatusConnecting {
				stats.LogWarn("TunnelPool", "隧道 [%s] (%s) 握手超时 (25s)，自动终止并回收资源", tunnelID, devName)
				t.mu.Lock()
				if t.cancelFunc != nil {
					t.cancelFunc()
				}
				t.mu.Unlock()
			}
		}
	}()

	return t, nil
}

func (p *Pool) probeUnlock(tunnelID string) {
	p.mu.RLock()
	t, ok := p.tunnels[tunnelID]
	p.mu.RUnlock()
	if !ok || t.Node == nil {
		return
	}

	if p.unlockDetector == nil {
		return
	}

	if cached := p.unlockDetector.GetUnlock(t.Node.IP); cached != nil {
		t.SetUnlock(cached)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	res := p.unlockDetector.ProbeTunnelInstance(ctx, t)
	t.SetUnlock(res)
}

func (p *Pool) StopTunnel(tunnelID string) error {
	p.mu.RLock()
	t, ok := p.tunnels[tunnelID]
	p.mu.RUnlock()
	if !ok {
		return fmt.Errorf("隧道 %s 不存在", tunnelID)
	}

	t.mu.Lock()
	if t.Status == StatusStopped {
		done := t.done
		monitored := t.monitored
		t.mu.Unlock()
		if monitored && done != nil {
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				return fmt.Errorf("隧道 %s 等待清理超时", tunnelID)
			}
		} else {
			p.cleanupTunnel(t, tunnelID)
		}
		return nil
	}
	t.Status = StatusStopped
	t.Message = "已手动停止"

	if t.cancelFunc != nil {
		t.cancelFunc()
		t.cancelFunc = nil
	}

	cmd := t.cmd
	done := t.done
	monitored := t.monitored

	if cmd != nil && cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	}
	t.mu.Unlock()

	if !monitored || done == nil {
		p.cleanupTunnel(t, tunnelID)
		return nil
	}

	select {
	case <-done:
		return nil
	case <-time.After(500 * time.Millisecond):
	}

	if cmd != nil && cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}

	select {
	case <-done:
		return nil
	case <-time.After(5 * time.Second):
		return fmt.Errorf("隧道 %s 进程退出超时", tunnelID)
	}
}

func (p *Pool) cleanupTunnel(t *Tunnel, tunnelID string) {
	t.cleanupOnce.Do(func() {
		t.mu.Lock()
		authPath := t.authPath
		confPath := t.confPath
		devName := t.DevName
		devIdx := t.DevIndex
		interfaceReady := t.interfaceReady
		t.interfaceReady = false
		done := t.done
		t.mu.Unlock()

		if authPath != "" {
			_ = os.Remove(authPath)
		}
		if confPath != "" {
			_ = os.Remove(confPath)
		}
		if t.Closer != nil {
			_ = t.Closer.Close()
		}
		if interfaceReady {
			if err := teardownTunnelInterface(devName, devIdx); err != nil {
				stats.LogWarn("TunnelPool", "清理隧道 %s 路由失败: %v", tunnelID, err)
			}
		}

		p.mu.Lock()
		if current, exists := p.tunnels[tunnelID]; exists && current == t {
			delete(p.tunnels, tunnelID)
		}
		p.freeDevIndexLocked(devIdx)
		p.mu.Unlock()

		if done != nil {
			close(done)
		}
	})
}

func setupTunnelInterface(devName string, devIndex int) error {
	if devName == "" {
		return nil
	}

	// 0. Ensure SSH policy routing is in place so SSH traffic can never be hijacked
	EnsureSSHPolicyRouting()

	tableID := 100 + devIndex

	// 1. Enable loose reverse path filtering while retaining the original values.
	if err := enableLooseRPFilter(devName); err != nil {
		return fmt.Errorf("设置 rp_filter 失败: %w", err)
	}

	// 2. Add policy routing rule and default route STRICTLY inside isolated tableID
	// NEVER touch the main routing table so eth0 default gateway and SSH port 22 are 100% untouched
	table := strconv.Itoa(tableID)
	// #nosec G204 -- no shell is used and all arguments are generated internally.
	if out, err := exec.Command("ip", "route", "replace", "default", "dev", devName, "table", table).CombinedOutput(); err != nil {
		_ = disableLooseRPFilter(devName)
		return fmt.Errorf("创建隔离默认路由失败: %w: %s", err, strings.TrimSpace(string(out)))
	}
	// #nosec G204 -- no shell is used and all arguments are generated internally.
	_ = exec.Command("ip", "rule", "del", "oif", devName, "table", fmt.Sprintf("%d", tableID)).Run()
	// #nosec G204 -- no shell is used and all arguments are generated internally.
	if out, err := exec.Command("ip", "rule", "add", "oif", devName, "table", table, "priority", "1000").CombinedOutput(); err != nil {
		// #nosec G204 -- no shell is used and all arguments are generated internally.
		_ = exec.Command("ip", "route", "del", "default", "dev", devName, "table", table).Run()
		_ = disableLooseRPFilter(devName)
		return fmt.Errorf("创建策略路由规则失败: %w: %s", err, strings.TrimSpace(string(out)))
	}

	stats.LogInfo("TunnelPool", "已为接口 %s 配置独立隔离策略路由 (Table %d) 与 rp_filter", devName, tableID)
	return nil
}

func teardownTunnelInterface(devName string, devIndex int) error {
	if devName == "" {
		return nil
	}
	tableID := 100 + devIndex
	table := strconv.Itoa(tableID)

	var errs []string
	// #nosec G204 -- no shell is used and all arguments are generated internally.
	if out, err := exec.Command("ip", "rule", "del", "oif", devName, "table", table).CombinedOutput(); err != nil {
		errs = append(errs, fmt.Sprintf("删除策略路由失败: %v: %s", err, strings.TrimSpace(string(out))))
	}
	// #nosec G204 -- no shell is used and all arguments are generated internally.
	if out, err := exec.Command("ip", "route", "del", "default", "dev", devName, "table", table).CombinedOutput(); err != nil {
		errs = append(errs, fmt.Sprintf("删除隔离默认路由失败: %v: %s", err, strings.TrimSpace(string(out))))
	}
	if err := disableLooseRPFilter(devName); err != nil {
		errs = append(errs, fmt.Sprintf("恢复 rp_filter 失败: %v", err))
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

func enableLooseRPFilter(devName string) error {
	rpFilterState.Lock()
	defer rpFilterState.Unlock()

	if _, ok := rpFilterState.iface[devName]; ok {
		return nil
	}

	allPath := "/proc/sys/net/ipv4/conf/all/rp_filter"
	ifacePath := filepath.Join("/proc/sys/net/ipv4/conf", devName, "rp_filter")

	if rpFilterState.allOriginal == "" {
		original, err := readProcSysctl(allPath)
		if err != nil {
			return err
		}
		rpFilterState.allOriginal = original
	}
	ifaceOriginal, err := readProcSysctl(ifacePath)
	if err != nil {
		return err
	}
	if err := writeProcSysctl(ifacePath, "2"); err != nil {
		return err
	}
	if err := writeProcSysctl(allPath, "2"); err != nil {
		_ = writeProcSysctl(ifacePath, ifaceOriginal)
		return err
	}
	rpFilterState.iface[devName] = ifaceOriginal
	return nil
}

func disableLooseRPFilter(devName string) error {
	rpFilterState.Lock()
	defer rpFilterState.Unlock()

	original, ok := rpFilterState.iface[devName]
	if !ok {
		return nil
	}
	delete(rpFilterState.iface, devName)

	var errs []string
	ifacePath := filepath.Join("/proc/sys/net/ipv4/conf", devName, "rp_filter")
	if err := writeProcSysctl(ifacePath, original); err != nil {
		errs = append(errs, err.Error())
	}
	if len(rpFilterState.iface) == 0 && rpFilterState.allOriginal != "" {
		if err := writeProcSysctl("/proc/sys/net/ipv4/conf/all/rp_filter", rpFilterState.allOriginal); err != nil {
			errs = append(errs, err.Error())
		} else {
			rpFilterState.allOriginal = ""
		}
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

func readProcSysctl(path string) (string, error) {
	// #nosec G304 -- callers construct paths from fixed sysctl roots and validated device names.
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

func writeProcSysctl(path, value string) error {
	// #nosec G304 -- callers construct paths from fixed sysctl roots and validated device names.
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(value)
	return err
}

func (p *Pool) ListTunnels() []*Tunnel {
	p.mu.RLock()
	defer p.mu.RUnlock()

	res := make([]*Tunnel, 0, len(p.tunnels))
	for _, t := range p.tunnels {
		if t.IsProbe {
			continue
		}
		t.mu.RLock()
		st := t.Status
		t.mu.RUnlock()
		if st == StatusConnecting || st == StatusConnected {
			res = append(res, t.Snapshot())
		}
	}

	// Stably sort by virtual device index ascending (tun0, tun1, tun2...)
	sort.Slice(res, func(i, j int) bool {
		return res[i].DevIndex < res[j].DevIndex
	})
	return res
}

func (p *Pool) ReapStaleTunnels() {
	p.mu.RLock()
	var stale []*Tunnel
	for _, t := range p.tunnels {
		t.mu.RLock()
		status := t.Status
		monitored := t.monitored
		isUserland := t.IsUserland
		t.mu.RUnlock()
		if (status == StatusFailed || status == StatusStopped) && !monitored {
			stale = append(stale, t)
		} else if isUserland && status == StatusConnected && !t.IsHealthy() {
			stale = append(stale, t)
		}
	}
	p.mu.RUnlock()

	for _, t := range stale {
		t.mu.Lock()
		if t.IsUserland && t.Status == StatusConnected {
			t.Status = StatusFailed
			t.Message = "用户态隧道心跳超时或已断开"
		}
		t.mu.Unlock()
		p.cleanupTunnel(t, t.ID)
	}
}

func (p *Pool) GetTunnel(id string) *Tunnel {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.tunnels[id]
}

// PrimaryTunnel returns the active non-probe primary tunnel (DevIndex == 0),
// unifying Kernel OpenVPN (tun0) and Userland SSTP (primary-userland) lookups.
func (p *Pool) PrimaryTunnel() *Tunnel {
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, t := range p.tunnels {
		if t == nil || t.IsProbe || t.DevIndex != 0 {
			continue
		}
		st := t.GetStatus()
		if st == StatusConnecting || st == StatusConnected {
			return t
		}
	}
	return nil
}

func (p *Pool) GetHealthyTunnels(targetIDs []string) []*Tunnel {
	p.mu.RLock()
	defer p.mu.RUnlock()

	// Bound IDs are indexed directly; avoid scanning the entire pool or
	// allocating a second map for a small explicit selection.
	capacity := len(p.tunnels)
	if len(targetIDs) > 0 && len(targetIDs) < capacity {
		capacity = len(targetIDs)
	}
	healthy := make([]*Tunnel, 0, capacity)
	visit := func(t *Tunnel) {
		if t != nil && !t.IsProbe && t.IsHealthy() {
			healthy = append(healthy, t)
		}
	}
	if len(targetIDs) > 0 {
		for i, id := range targetIDs {
			duplicate := false
			for _, prior := range targetIDs[:i] {
				if prior == id {
					duplicate = true
					break
				}
			}
			if !duplicate {
				visit(p.tunnels[id])
			}
		}
	} else {
		for _, t := range p.tunnels {
			visit(t)
		}
	}

	available := 0
	for _, t := range healthy {
		if t.IsAvailable() {
			healthy[available] = t
			available++
		}
	}
	if available > 0 {
		return healthy[:available]
	}
	return healthy
}

func (p *Pool) SetPersistDebounce(delay time.Duration) {
	if p != nil && p.unlockDetector != nil {
		p.unlockDetector.SetPersistDebounce(delay)
	}
}

func (p *Pool) Flush() error {
	if p != nil && p.unlockDetector != nil {
		return p.unlockDetector.Flush()
	}
	return nil
}

func (p *Pool) CloseAll() {
	p.mu.RLock()
	ids := make([]string, 0, len(p.tunnels))
	for id := range p.tunnels {
		ids = append(ids, id)
	}
	p.mu.RUnlock()

	for _, id := range ids {
		_ = p.StopTunnel(id)
	}
	if p.unlockDetector != nil {
		_ = p.unlockDetector.Close()
	}
}

// prepareSafeOpenVPNConfig strictly purges any dangerous directives (routes, default gateway,
// DNS manipulation, scripts) and injects bulletproof isolation flags including route-noexec.
func prepareSafeOpenVPNConfig(configData, authPath, devName string, node ...*nodes.Node) []string {
	lines := strings.Split(configData, "\n")
	var modified []string
	hasRemote := false

	for _, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		trimmed = strings.TrimRight(trimmed, "\r")
		if trimmed == "" {
			continue
		}
		// Keep inline certificates and keys intact
		if strings.HasPrefix(trimmed, "-----BEGIN") || strings.HasPrefix(trimmed, "-----END") {
			modified = append(modified, trimmed)
			continue
		}
		// Strip comments
		if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") {
			continue
		}

		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "remote ") || strings.HasPrefix(lower, "remote\t") {
			hasRemote = true
		}
		// Strictly filter out any directives that could affect routing, gateway, DNS, scripts, device name, or credentials
		if strings.HasPrefix(lower, "auth-user-pass") ||
			strings.HasPrefix(lower, "dev ") ||
			strings.HasPrefix(lower, "dev\t") ||
			strings.HasPrefix(lower, "dev-type") ||
			strings.HasPrefix(lower, "verb ") ||
			strings.HasPrefix(lower, "verb\t") ||
			strings.HasPrefix(lower, "redirect-gateway") ||
			strings.HasPrefix(lower, "redirect-private") ||
			strings.HasPrefix(lower, "route-gateway") ||
			strings.HasPrefix(lower, "route") ||
			strings.HasPrefix(lower, "dhcp-option") ||
			strings.HasPrefix(lower, "block-outside-dns") ||
			strings.HasPrefix(lower, "register-dns") ||
			strings.HasPrefix(lower, "topology") ||
			strings.HasPrefix(lower, "up ") ||
			strings.HasPrefix(lower, "up\t") ||
			strings.HasPrefix(lower, "down ") ||
			strings.HasPrefix(lower, "down\t") ||
			strings.HasPrefix(lower, "script-security") ||
			strings.HasPrefix(lower, "iproute") {
			continue
		}
		modified = append(modified, trimmed)
	}

	// Ensure remote is specified if missing from raw config
	if !hasRemote && len(node) > 0 && node[0] != nil && node[0].IP != "" && node[0].Port > 0 {
		proto := strings.ToLower(node[0].Proto)
		if proto == "" {
			proto = "udp"
		}
		modified = append([]string{fmt.Sprintf("remote %s %d %s", node[0].IP, node[0].Port, proto)}, modified...)
		hasRemote = true
	}

	// Append bulletproof isolation and anti-hijack flags
	extraFlags := []string{
		"auth-user-pass " + authPath,
		fmt.Sprintf("dev %s", devName),
		"dev-type tun",
		"verb 3",
		// 1. route-noexec: Core OS-level routing protection.
		// Instructs OpenVPN to NEVER execute 'ip route' or modify system routing tables under any circumstances.
		"route-noexec",
		// 2. route-nopull: Refuse to accept route parameters pushed from remote VPN servers.
		"route-nopull",
		// 3. Comprehensive pull-filter to drop any pushed gateway, route, DNS, or script options
		"pull-filter ignore \"redirect-gateway\"",
		"pull-filter ignore \"redirect-private\"",
		"pull-filter ignore \"route-gateway\"",
		"pull-filter ignore \"route\"",
		"pull-filter ignore \"route-ipv6\"",
		"pull-filter ignore \"dhcp-option\"",
		"pull-filter ignore \"topology\"",
		"pull-filter ignore \"block-outside-dns\"",
		"pull-filter ignore \"register-dns\"",
		"pull-filter ignore \"ip-win32\"",
		// 4. Prohibit OpenVPN from executing external scripts
		"script-security 1",
	}

	// Only add nobind when remote directive is present (OpenVPN rejects nobind without remote)
	if hasRemote {
		extraFlags = append(extraFlags, "nobind")
	}

	extraFlags = append(extraFlags,
		"connect-retry 1 2",
		"connect-retry-max 2",
		"resolv-retry 2",
		"connect-timeout 8",
		"ping 5",
		"ping-restart 12",
		"sndbuf 524288",
		"rcvbuf 524288",
		"txqueuelen 1000",
	)

	modified = append(modified, extraFlags...)
	return modified
}

// EnsureSSHPolicyRouting configures Linux policy routing rules ensuring SSH traffic
// (both source port and destination port) always uses the main routing table,
// guaranteeing host SSH connectivity is 100% immune to any tunnel routing changes.
func EnsureSSHPolicyRouting() {
	if runtime.GOOS != "linux" {
		return
	}

	sshPorts := detectSSHPorts()
	for _, p := range sshPorts {
		portStr := strconv.Itoa(p)
		ensureIPRule("sport", portStr, "main", "50")
		ensureIPRule("dport", portStr, "main", "50")
	}
}

func detectSSHPorts() []int {
	ports := map[int]bool{22: true}

	parseSSHDConfigFile("/etc/ssh/sshd_config", ports)

	matches, _ := filepath.Glob("/etc/ssh/sshd_config.d/*.conf")
	for _, m := range matches {
		parseSSHDConfigFile(m, ports)
	}

	var res []int
	for p := range ports {
		if p > 0 && p <= 65535 {
			res = append(res, p)
		}
	}
	sort.Ints(res)
	return res
}

func parseSSHDConfigFile(path string, ports map[int]bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		parts := strings.Fields(trimmed)
		if len(parts) >= 2 && strings.EqualFold(parts[0], "Port") {
			if p, err := strconv.Atoi(parts[1]); err == nil && p > 0 && p <= 65535 {
				ports[p] = true
			}
		}
	}
}

func ensureIPRule(selector, val, table, pref string) {
	out, err := exec.Command("ip", "rule", "show").Output()
	if err == nil {
		pattern := fmt.Sprintf("%s %s lookup %s", selector, val, table)
		if strings.Contains(string(out), pattern) {
			return
		}
	}

	cmd := exec.Command("ip", "rule", "add", selector, val, "table", table, "priority", pref)
	if out, err := cmd.CombinedOutput(); err != nil {
		// Log debug/warn only: some non-root or stripped container environments may restrict ip rule
		stats.LogWarn("TunnelPool", "配置 SSH 专用保护策略路由 (%s %s -> %s) 失败: %v (%s)",
			selector, val, table, err, strings.TrimSpace(string(out)))
	} else {
		stats.LogInfo("TunnelPool", "已激活 SSH 防断连保护策略路由: %s %s -> table %s (优先级 %s)",
			selector, val, table, pref)
	}
}
