package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"aimili-vpngate-go/pkg/config"
	"aimili-vpngate-go/pkg/nodes"
	"aimili-vpngate-go/pkg/notify"
	"aimili-vpngate-go/pkg/proxy"
	"aimili-vpngate-go/pkg/server"
	"aimili-vpngate-go/pkg/stats"
	"aimili-vpngate-go/pkg/tunnel"
	"aimili-vpngate-go/pkg/vpn"
	singboxscripts "aimili-vpngate-go/scripts/singbox"
)

// enabledSystemPrimaryGroup returns the enabled system-primary dynamic group, or
// nil when the primary egress is not managed by a dynamic group.
func enabledSystemPrimaryGroup(mgr *tunnel.DynamicGroupManager) *tunnel.DynamicGroup {
	if mgr == nil {
		return nil
	}
	for _, g := range mgr.ListGroups() {
		if g == nil || !g.Enabled {
			continue
		}
		if g.IsSystem || g.ID == tunnel.SystemPrimaryGroupID {
			return g
		}
	}
	return nil
}

func main() {
	showVersion := flag.Bool("version", false, "显示程序版本号")
	extractSingbox := flag.String("extract-singbox", "", "释放内置的 sing-box 管理脚本到指定目录 (例如 /etc/sing-box/sh)")
	flag.Parse()

	if *showVersion {
		fmt.Printf("NXGate Multi-Egress Gateway v%s\n", config.Version)
		os.Exit(0)
	}

	if *extractSingbox != "" {
		targetDir := *extractSingbox
		if targetDir == "default" {
			targetDir = "/etc/sing-box/sh"
		}
		if err := singboxscripts.ExtractTo(targetDir); err != nil {
			fmt.Fprintf(os.Stderr, "释放 sing-box 脚本失败: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("✓ 成功释放 sing-box 管理脚本至: %s\n", targetDir)
		os.Exit(0)
	}

	cfg := config.LoadConfig()

	// Initialize log ring buffer & traffic meter
	_ = stats.InitRingLog(1000)
	stats.StartTrafficTicker()

	stats.LogInfo("Main", "=== NXGate 自适应多出口路由网关 (v%s) 启动中 ===", config.Version)

	// Preflight checks & SSH anti-lockout protection
	tunnel.EnsureSSHPolicyRouting()
	if err := vpn.CheckTUNDevice(); err != nil {
		stats.LogWarn("Main", "警告: %v", err)
	}

	// Initialize components
	nodePool := nodes.NewNodePool(cfg)
	nodePool.SetPersistDebounce(1500 * time.Millisecond)
	tunnelPool := tunnel.NewPool(cfg, nodePool)
	tunnelPool.SetPersistDebounce(1500 * time.Millisecond)
	vpnMgr := vpn.NewManager(cfg, nodePool, tunnelPool)
	dynamicGroupMgr := tunnel.NewDynamicGroupManager(cfg, tunnelPool, nodePool)
	dynamicGroupMgr.SetPrimaryConnector(vpnMgr)
	portMgr := proxy.NewMultiPortManager(cfg, tunnelPool, dynamicGroupMgr)
	// Primary egress failover must respect the system-primary dynamic group's
	// constraints instead of falling back to an unconstrained global best-node
	// pick (which silently ignores country / IP-type / purity / unlock filters).
	vpnMgr.SetPrimaryFailoverDelegate(func() bool {
		g := enabledSystemPrimaryGroup(dynamicGroupMgr)
		if g == nil {
			return false
		}
		stats.LogInfo("VPN", "主出口由动态组 [%s] 托管，转交动态组按既定约束重新评估选路", g.Name)
		dynamicGroupMgr.EnqueueGroupEvaluation(g.ID)
		return true
	})
	vpnMgr.SetAutoRotateGuard(func() bool {
		return enabledSystemPrimaryGroup(dynamicGroupMgr) != nil
	})
	notifier := notify.NewTelegramNotifier(cfg)
	webServer := server.NewServer(cfg, nodePool, vpnMgr, tunnelPool, dynamicGroupMgr, portMgr, notifier)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 1. Start Multi-Port Proxy Manager
	portMgr.StartAll()

	// 2. Start Web Server
	go func() {
		if err := webServer.Start(ctx); err != nil {
			stats.LogError("Server", "Web 服务异常退出: %v", err)
		}
	}()

	// 3. Start VPN Health Checker, Auto Rotator, and Dynamic Groups Evaluator
	vpnMgr.StartHealthChecker(ctx)
	vpnMgr.StartAutoRotator(ctx)
	dynamicGroupMgr.StartEvaluationLoop(ctx)

	// 4. Start Telegram Bot Polling & Alerting
	notifier.StartPolling(ctx, func(cmd, args string) string {
		switch cmd {
		case "/status":
			tr := stats.GetTrafficTracker().Snapshot()
			state := vpnMgr.Snapshot()
			tuns := tunnelPool.ListTunnels()
			return fmt.Sprintf("📊 <b>NXGate 实时状态</b>\n\n"+
				"<b>版本:</b> v%s\n"+
				"<b>主隧道状态:</b> %s (%s)\n"+
				"<b>并发在线出口:</b> %d 个\n"+
				"<b>活跃代理连接:</b> %d\n"+
				"<b>上行网速:</b> %.2f KB/s (总计 %d MB)\n"+
				"<b>下行网速:</b> %.2f KB/s (总计 %d MB)\n"+
				"<b>主隧道运行:</b> %d 秒",
				config.Version,
				state.Status, state.ActiveNodeID,
				len(tuns),
				tr.ActiveConnections,
				float64(tr.UploadSpeedBps)/1024, tr.TotalUploadBytes/(1024*1024),
				float64(tr.DownloadSpeedBps)/1024, tr.TotalDownloadBytes/(1024*1024),
				state.UptimeSeconds)

		case "/tunnels":
			tuns := tunnelPool.ListTunnels()
			if len(tuns) == 0 {
				return "暂无独立并发隧道运行中。"
			}
			var sb strings.Builder
			sb.WriteString(fmt.Sprintf("🌐 <b>在线隧道列表 (%d 个):</b>\n\n", len(tuns)))
			for _, t := range tuns {
				nodeIP := ""
				cShort := ""
				if t.Node != nil {
					nodeIP = t.Node.IP
					cShort = t.Node.CountryShort
				}
				sb.WriteString(fmt.Sprintf("• <b>%s</b>: %s (%s) - %s [在线 %d 秒]\n",
					t.DevName, nodeIP, cShort, t.Status, t.Uptime))
			}
			return sb.String()

		case "/rotate":
			go func() {
				for _, g := range dynamicGroupMgr.ListGroups() {
					if g.Enabled {
						dynamicGroupMgr.EvaluateGroup(context.Background(), g)
					}
				}
			}()
			return "⚡ 已在后台触发全量动态自适应组重评与轮换！"

		case "/ping":
			return "🏓 Pong! NXGate 代理守护进程正常运行中。"

		case "/start", "/help":
			fallthrough
		default:
			return "🤖 <b>NXGate 交互控制指令菜单</b>\n\n" +
				"<code>/status</code> - 查看网关运行状态与流量\n" +
				"<code>/tunnels</code> - 查看当前在线隧道列表\n" +
				"<code>/rotate</code> - 立即触发自适应池节点轮换\n" +
				"<code>/ping</code> - 测试守护进程存活响应\n" +
				"<code>/help</code> - 显示帮助菜单"
		}
	})

	go func() {
		time.Sleep(3 * time.Second)
		notifier.NotifyStartup(config.Version, cfg.ProxyPort, cfg.UIPath)
	}()

	// 4. Initial fetch of nodes and auto-connect
	go func() {
		time.Sleep(500 * time.Millisecond)
		stats.LogInfo("Main", "正在初始化节点池并拉取候选节点...")
		if err := nodePool.Refresh(ctx); err != nil {
			stats.LogWarn("Main", "初次拉取节点失败: %v，等待定时任务重试", err)
		} else if g := enabledSystemPrimaryGroup(dynamicGroupMgr); g != nil {
			// The system-primary dynamic group owns the primary egress: it applies
			// country / IP-type / purity / unlock constraints that a global
			// "best node" pick cannot honour. Running both would race and let the
			// unconstrained pick tear down the group's tunnel seconds after it
			// was established.
			stats.LogInfo("Main", "检测到已启用的主出口动态组 [%s]，主网关交由动态组托管，跳过全局最优节点自动连接", g.Name)
		} else {
			best := nodePool.SelectBest()
			if best != nil {
				stats.LogInfo("Main", "检测到最优候选节点 [%s] (%s)，准备自动建立 VPN 连接...", best.ID, best.CountryShort)
				_ = vpnMgr.Connect(best)
			}
		}

		// Periodic node list refresh
		ticker := time.NewTicker(cfg.FetchInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				stats.LogInfo("Main", "正在执行周期性节点列表增量刷新...")
				_ = nodePool.Refresh(ctx)
			}
		}
	}()

	// Print startup summary banner (terminal output includes credentials for host operator)
	adminURL := config.WebAccessURL(cfg.UIHost, cfg.UIPort, cfg.UIPath)
	fmt.Printf("\n-------------------------------------------------------------\n")
	fmt.Printf("NXGate Web 监听   : %s:%d\n", cfg.UIHost, cfg.UIPort)
	fmt.Printf("NXGate Web 控制台 : %s\n", adminURL)
	fmt.Printf("访问提示         : <SERVER-IP> 请替换为可达的服务器 IP/域名；公网访问需防火墙/NAT 放行，建议 HTTPS 反代。\n")
	if cfg.IsUIAuthEnabled() {
		fmt.Printf("管理账号 / 密码   : %s / %s\n", cfg.UIUsername, cfg.UIPassword)
	} else {
		fmt.Printf("管理账号 / 密码   : 已禁用 (无鉴权)\n")
	}
	if cfg.IsPublicUnauthenticated() {
		fmt.Printf("安全警告         : Web 控制台当前在公网地址 (%s) 上无鉴权暴露，建议配合反代鉴权或绑定 127.0.0.1！\n", cfg.UIHost)
	}
	fmt.Printf("本地代理网关     : %s:%d (支持 SOCKS5 / HTTP / HTTPS CONNECT)\n", cfg.ProxyHost, cfg.ProxyPort)
	fmt.Printf("Prometheus 指标  : http://<VPS-IP>:%d/metrics\n", cfg.UIPort)
	fmt.Printf("-------------------------------------------------------------\n\n")

	// Log masked version into RingLog for telemetry and SSE safety
	stats.LogInfo("Main", "Web 管理控制台 : %s", adminURL)
	if cfg.IsUIAuthEnabled() {
		stats.LogInfo("Main", "管理账号 : %s (密码已就绪，已安全脱敏)", cfg.UIUsername)
	} else {
		stats.LogInfo("Main", "管理鉴权 : 已禁用 (无基础认证)")
	}
	stats.LogInfo("Main", "本地代理网关   : %s:%d (支持 SOCKS5 / HTTP / HTTPS CONNECT)", cfg.ProxyHost, cfg.ProxyPort)
	stats.LogInfo("Main", "Prometheus 指标: http://<VPS-IP>:%d/metrics", cfg.UIPort)
	stats.LogInfo("Main", "-------------------------------------------------------------")

	// Wait for termination signal
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	sig := <-sigCh

	stats.LogInfo("Main", "收到系统退出信号 (%v)，正在安全退出...", sig)
	cancel()

	// Graceful cleanup
	vpnMgr.Disconnect("程序收到终止信号退出")
	tunnelPool.CloseAll()
	portMgr.StopAll()

	waitDone := make(chan struct{})
	go func() {
		vpnMgr.Wait()
		close(waitDone)
	}()
	select {
	case <-waitDone:
	case <-time.After(3 * time.Second):
		stats.LogWarn("Main", "等待后台 VPN 协程退出超时，继续退出进程")
	}
	if err := nodePool.Close(); err != nil {
		stats.LogWarn("Main", "退出时刷新节点库持久化缓存失败: %v", err)
	}
	stats.LogInfo("Main", "NXGate 服务已成功安全停止。")
}
