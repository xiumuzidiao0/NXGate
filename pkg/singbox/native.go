package singbox

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"aimili-vpngate-go/pkg/storage"
)

// NativeManager manages sing-box configuration files, cryptographic key material,
// validation (`sing-box check`), and process reloading natively in Go without shelling
// out to legacy Bash/jq/sed scripts.
type NativeManager struct {
	CoreDir     string
	CoreBin     string
	ConfDir     string
	ConfigPath  string
	TLSCertPath string
	TLSKeyPath  string
	SubJSONPath string
	ServerAddr  string // Optional override for generated share URLs (resolved lazily if empty)

	// Optional hooks for unit testing and custom runtime integration.
	CheckFunc   func(ctx context.Context) error
	ReloadFunc  func(ctx context.Context) error
	VersionFunc func(ctx context.Context) string
	RunningFunc func() (bool, int)

	mu            sync.Mutex
	cachedVersion string
	cachedAddr    string
}

var defaultRealitySNIs = []string{
	"www.microsoft.com",
	"www.apple.com",
	"www.cloudflare.com",
	"aws.amazon.com",
	"www.icloud.com",
}

// NewNativeManager builds a NativeManager using standard NXGate/sing-box paths,
// honoring SINGBOX_DIR, SINGBOX_BIN, SINGBOX_CONF_DIR, and SINGBOX_CONFIG_JSON overrides.
func NewNativeManager(coreDir, coreBin string) *NativeManager {
	if coreDir == "" {
		coreDir = strings.TrimSpace(os.Getenv("SINGBOX_DIR"))
	}
	if coreDir == "" {
		coreDir = "/etc/sing-box"
	}
	confDir := strings.TrimSpace(os.Getenv("SINGBOX_CONF_DIR"))
	if confDir == "" {
		confDir = filepath.Join(coreDir, "conf")
	}
	configPath := strings.TrimSpace(os.Getenv("SINGBOX_CONFIG_JSON"))
	if configPath == "" {
		configPath = filepath.Join(coreDir, "config.json")
	}
	if coreBin == "" {
		coreBin = resolveRealSingBoxBinary(coreDir)
	}
	return &NativeManager{
		CoreDir:     coreDir,
		CoreBin:     coreBin,
		ConfDir:     confDir,
		ConfigPath:  configPath,
		TLSCertPath: filepath.Join(coreDir, "bin", "tls.cer"),
		TLSKeyPath:  filepath.Join(coreDir, "bin", "tls.key"),
		SubJSONPath: filepath.Join(coreDir, "sub.json"),
	}
}

func isShellScriptFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 2)
	n, _ := f.Read(buf)
	return n == 2 && buf[0] == '#' && buf[1] == '!'
}

func resolveRealSingBoxBinary(coreDir string) string {
	candidates := []string{}
	if envBin := strings.TrimSpace(os.Getenv("SINGBOX_BIN")); envBin != "" {
		candidates = append(candidates, envBin)
	}
	if coreDir != "" {
		candidates = append(candidates, filepath.Join(coreDir, "bin", "sing-box"))
	}
	candidates = append(candidates, "/etc/sing-box/bin/sing-box", "/usr/bin/sing-box", "/usr/local/bin/sing-box")
	if p, err := exec.LookPath("sing-box"); err == nil {
		candidates = append(candidates, p)
	}
	for _, p := range candidates {
		fi, err := os.Stat(p)
		if err != nil || fi.IsDir() || fi.Mode()&0111 == 0 {
			continue
		}
		if isShellScriptFile(p) {
			continue
		}
		return p
	}
	return ""
}

// IsInstalled reports whether the native sing-box core binary or config directory is available.
func (m *NativeManager) IsInstalled() bool {
	if m == nil {
		return false
	}
	if m.CoreBin != "" {
		if fi, err := os.Stat(m.CoreBin); err == nil && !fi.IsDir() {
			return true
		}
	}
	if m.ConfDir != "" {
		if fi, err := os.Stat(m.ConfDir); err == nil && fi.IsDir() {
			return true
		}
	}
	return false
}

// GetStatus inspects sing-box version, running PID, node count, and subscription state natively.
func (m *NativeManager) GetStatus(ctx context.Context) (*StatusResponse, error) {
	resp := &StatusResponse{
		OK:         true,
		Installed:  m.IsInstalled(),
		BinaryPath: m.CoreBin,
	}
	resp.Core.Name = "sing-box"
	resp.Core.ScriptVersion = "native-go"

	if !resp.Installed {
		resp.Core.Version = "not installed"
		return resp, nil
	}

	resp.Core.Version = m.coreVersion(ctx)
	running, pid := m.detectRunning()
	resp.Core.Running = running
	resp.Core.PID = pid

	if files, err := m.listConfFiles(); err == nil {
		resp.NodeCount = len(files)
	}
	if m.SubJSONPath != "" {
		if _, err := os.Stat(m.SubJSONPath); err == nil {
			resp.SubscriptionEnabled = true
		}
	}
	return resp, nil
}

func (m *NativeManager) coreVersion(ctx context.Context) string {
	if m.VersionFunc != nil {
		return m.VersionFunc(ctx)
	}
	m.mu.Lock()
	if m.cachedVersion != "" {
		v := m.cachedVersion
		m.mu.Unlock()
		return v
	}
	m.mu.Unlock()

	if m.CoreBin == "" {
		return "unknown"
	}
	vCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	// #nosec G204 -- CoreBin is resolved from fixed binary paths or explicit env override.
	out, err := exec.CommandContext(vCtx, m.CoreBin, "version").Output()
	if err != nil {
		return "unknown"
	}
	firstLine := strings.TrimSpace(strings.Split(string(out), "\n")[0])
	fields := strings.Fields(firstLine)
	ver := firstLine
	if len(fields) >= 3 && strings.EqualFold(fields[0], "sing-box") && strings.EqualFold(fields[1], "version") {
		ver = fields[2]
	}
	if ver == "" {
		ver = "unknown"
	}
	m.mu.Lock()
	m.cachedVersion = ver
	m.mu.Unlock()
	return ver
}

func (m *NativeManager) detectRunning() (bool, int) {
	if m.RunningFunc != nil {
		return m.RunningFunc()
	}
	if pid := findRunningProcessPID(m.CoreBin); pid > 0 {
		return true, pid
	}
	return false, 0
}

func findRunningProcessPID(coreBin string) int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0
	}
	selfPID := os.Getpid()
	targetBase := filepath.Base(coreBin)
	if targetBase == "" || targetBase == "." {
		targetBase = "sing-box"
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 1 || pid == selfPID {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "cmdline"))
		if err != nil || len(raw) == 0 {
			continue
		}
		parts := bytes.Split(raw, []byte{0})
		if len(parts) == 0 {
			continue
		}
		exe := string(parts[0])
		if exe == coreBin || filepath.Base(exe) == targetBase {
			// Ensure it is an actual sing-box runtime process (not e.g. nxgate or shell wrapper).
			for _, arg := range parts[1:] {
				if string(arg) == "run" {
					return pid
				}
			}
		}
	}
	return 0
}

func (m *NativeManager) listConfFiles() ([]string, error) {
	entries, err := os.ReadDir(m.ConfDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	files := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		if strings.HasPrefix(name, "dynamic-port-") && strings.Contains(name, "-link") {
			continue
		}
		files = append(files, name)
	}
	sort.Strings(files)
	return files, nil
}

// ListNodes parses every sing-box node JSON under ConfDir directly in Go.
func (m *NativeManager) ListNodes(ctx context.Context) ([]Node, error) {
	files, err := m.listConfFiles()
	if err != nil {
		return nil, err
	}
	res := make([]Node, 0, len(files))
	for _, name := range files {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		node, err := m.ParseNodeFile(filepath.Join(m.ConfDir, name))
		if err != nil || node == nil {
			continue
		}
		res = append(res, *node)
	}
	return res, nil
}

// SetServerAddr updates the optional host/IP override for generated share URLs
// and clears any cached auto-detected address.
func (m *NativeManager) SetServerAddr(addr string) {
	if m == nil {
		return
	}
	trimmed := strings.Trim(strings.TrimSpace(addr), "[]")
	m.mu.Lock()
	m.ServerAddr = trimmed
	m.cachedAddr = ""
	m.mu.Unlock()
}

// IsNonPublicIP reports whether ip is nil or belongs to loopback, RFC 1918 / ULA private,
// link-local, CGNAT (100.64.0.0/10), benchmarking (198.18.0.0/15), multicast, unspecified,
// or reserved ranges that remote proxy clients cannot dial over the public Internet.
func IsNonPublicIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 0 || ip4[0] >= 240 {
			return true
		}
		// RFC 6598 CGNAT (Tailscale / carrier-grade NAT / cloud internal)
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return true
		}
		// RFC 2544 benchmarking / fake-ip ranges
		if ip4[0] == 198 && (ip4[1] == 18 || ip4[1] == 19) {
			return true
		}
	}
	return false
}

// IsNonPublicHost reports whether host is empty, a placeholder ("auto"), localhost,
// or an IP literal belonging to a non-public range. Domain names are treated as public.
func IsNonPublicHost(host string) bool {
	h := strings.Trim(strings.TrimSpace(host), "[]")
	if h == "" {
		return true
	}
	lower := strings.ToLower(h)
	if lower == "auto" || lower == "localhost" || strings.HasSuffix(lower, ".localhost") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return IsNonPublicIP(ip)
	}
	return false
}

func isVirtualInterfaceName(name string) bool {
	lower := strings.ToLower(name)
	for _, prefix := range []string{
		"lo", "tun", "tap", "wg", "docker", "br-", "veth", "virbr",
		"tailscale", "cni", "flannel", "kube", "zt", "utun", "ppp", "sit", "dummy",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

// DetectPublicInterfaceIPv4 returns the first globally routable unicast IPv4 on an UP
// non-virtual network interface, or "" if none is assigned locally.
func DetectPublicInterfaceIPv4() string {
	v4, _ := detectPublicInterfaceIPs()
	return v4
}

// DetectPublicInterfaceIP inspects local non-virtual UP network interfaces and returns
// the first globally routable unicast IP (preferring IPv4 over IPv6), or "" if none exist.
func DetectPublicInterfaceIP() string {
	v4, v6 := detectPublicInterfaceIPs()
	if v4 != "" {
		return v4
	}
	return v6
}

// DetectPublicInterfaceIPv6 returns the first globally routable unicast IPv6 on an UP
// non-virtual network interface, or "" if none is assigned locally.
func DetectPublicInterfaceIPv6() string {
	_, v6 := detectPublicInterfaceIPs()
	return v6
}

func detectPublicInterfaceIPs() (ipv4, ipv6 string) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "", ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if isVirtualInterfaceName(iface.Name) {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || IsNonPublicIP(ip) {
				continue
			}
			if v4 := ip.To4(); v4 != nil {
				if ipv4 == "" {
					ipv4 = v4.String()
				}
			} else if ipv6 == "" && ip.IsGlobalUnicast() {
				ipv6 = ip.String()
			}
		}
		if ipv4 != "" {
			return ipv4, ipv6
		}
	}
	return ipv4, ipv6
}

func (m *NativeManager) resolveShareAddr() string {
	m.mu.Lock()
	override := strings.Trim(strings.TrimSpace(m.ServerAddr), "[]")
	cached := m.cachedAddr
	m.mu.Unlock()
	if override != "" {
		return override
	}
	if cached != "" && !IsNonPublicHost(cached) {
		return cached
	}

	if pub := DetectPublicInterfaceIP(); pub != "" {
		m.mu.Lock()
		m.cachedAddr = pub
		m.mu.Unlock()
		return pub
	}

	// Fallback to any non-loopback non-virtual IPv4 only when no public interface IP exists.
	// Do not cache non-public fallbacks so a later public interface is picked up immediately.
	if ifaces, err := net.Interfaces(); err == nil {
		for _, iface := range ifaces {
			if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 || isVirtualInterfaceName(iface.Name) {
				continue
			}
			addrs, err := iface.Addrs()
			if err != nil {
				continue
			}
			for _, a := range addrs {
				var ip net.IP
				switch v := a.(type) {
				case *net.IPNet:
					ip = v.IP
				case *net.IPAddr:
					ip = v.IP
				}
				if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
					continue
				}
				if v4 := ip.To4(); v4 != nil {
					return v4.String()
				}
			}
		}
	}
	return "127.0.0.1"
}

// FormatHostForURL wraps bare IPv6 literals in square brackets for URI host positions.
func FormatHostForURL(addr string) string {
	return formatHostForURL(addr)
}

func formatHostForURL(addr string) string {
	if strings.Contains(addr, ":") && !strings.HasPrefix(addr, "[") {
		return "[" + addr + "]"
	}
	return addr
}

// ParseNodeFile decodes a single sing-box inbound JSON file into the unified Node model.
func (m *NativeManager) ParseNodeFile(fullPath string) (*Node, error) {
	raw, err := os.ReadFile(fullPath)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}

	inbounds, _ := doc["inbounds"].([]any)
	if len(inbounds) == 0 {
		return nil, fmt.Errorf("missing inbounds in %s", fullPath)
	}
	inb, _ := inbounds[0].(map[string]any)
	if inb == nil {
		return nil, fmt.Errorf("invalid inbound object in %s", fullPath)
	}

	fileName := filepath.Base(fullPath)
	tag := strField(inb, "tag")
	if tag == "" {
		tag = fileName
	}
	rawProto := strings.ToLower(strField(inb, "type"))
	port := intField(inb, "listen_port")

	var uuidVal, password, username, flow string
	if users, ok := inb["users"].([]any); ok && len(users) > 0 {
		if u0, ok := users[0].(map[string]any); ok {
			uuidVal = strField(u0, "uuid")
			password = strField(u0, "password")
			username = strField(u0, "username")
			flow = strField(u0, "flow")
		}
	}
	ssMethod := strField(inb, "method")
	if rawProto == "shadowsocks" && password == "" {
		password = strField(inb, "password")
	}

	var transportType, pathVal, hostVal string
	if tr, ok := inb["transport"].(map[string]any); ok {
		transportType = strings.ToLower(strField(tr, "type"))
		pathVal = strField(tr, "path")
		if hdrs, ok := tr["headers"].(map[string]any); ok {
			hostVal = strField(hdrs, "host")
			if hostVal == "" {
				hostVal = strField(hdrs, "Host")
			}
		}
	}

	var sni, privKey, pbk, anytlsDomain string
	isReality := false
	tlsEnabled := false
	if tlsMap, ok := inb["tls"].(map[string]any); ok {
		tlsEnabled = boolField(tlsMap, "enabled")
		sni = strField(tlsMap, "server_name")
		if rel, ok := tlsMap["reality"].(map[string]any); ok && (boolField(rel, "enabled") || strField(rel, "private_key") != "") {
			isReality = true
			privKey = strField(rel, "private_key")
		}
		if rawProto == "anytls" {
			if cp, ok := tlsMap["certificate_provider"].(map[string]any); ok {
				anytlsDomain = firstStringInSlice(cp["domain"])
			}
			if anytlsDomain == "" {
				if acme, ok := tlsMap["acme"].(map[string]any); ok {
					anytlsDomain = firstStringInSlice(acme["domain"])
				}
			}
			if strings.EqualFold(anytlsDomain, "auto") {
				anytlsDomain = ""
			}
		}
	}

	// Extract REALITY public key marker and custom outbound spec from outbounds[].
	var obSpec *OutboundSpec
	if outbounds, ok := doc["outbounds"].([]any); ok {
		for _, item := range outbounds {
			om, ok := item.(map[string]any)
			if !ok {
				continue
			}
			otag := strField(om, "tag")
			if strings.HasPrefix(otag, "public_key_") && pbk == "" {
				pbk = strings.TrimPrefix(otag, "public_key_")
			}
			if strings.HasPrefix(otag, "out-") && obSpec == nil {
				srv := strField(om, "server")
				oport := intField(om, "server_port")
				otype := strings.ToLower(strField(om, "type"))
				if otype == "" {
					otype = "socks"
				}
				if srv != "" && oport > 0 {
					obSpec = &OutboundSpec{
						Type:     otype,
						Server:   srv,
						Port:     oport,
						Username: strField(om, "username"),
						Password: strField(om, "password"),
					}
				}
			}
		}
	}

	// If REALITY config lacks the legacy public_key_* tag, derive public key mathematically from private_key.
	if isReality && pbk == "" && privKey != "" {
		if derived, err := deriveRealityPublicKey(privKey); err == nil {
			pbk = derived
		}
	}

	network := transportType
	if network == "" {
		switch rawProto {
		case "hysteria2":
			network = "udp"
		case "tuic":
			network = "quic"
		default:
			network = "tcp"
		}
	}

	displayProto := formatDisplayProtocol(rawProto, transportType, isReality, tlsEnabled, hostVal, fileName)

	addr := hostVal
	if addr == "" && anytlsDomain != "" {
		addr = anytlsDomain
	}
	if addr == "" || strings.EqualFold(addr, "auto") {
		addr = m.resolveShareAddr()
	}

	node := &Node{
		Name:         fileName,
		Tag:          tag,
		Protocol:     displayProto,
		RawProtocol:  rawProto,
		Network:      network,
		Port:         port,
		Address:      addr,
		UUID:         uuidVal,
		Password:     password,
		Username:     username,
		SSMethod:     ssMethod,
		SNI:          sni,
		Host:         hostVal,
		Path:         pathVal,
		PBK:          pbk,
		Flow:         flow,
		Outbound:     "direct",
		OutboundType: "direct",
	}
	if obSpec != nil {
		node.Outbound = obSpec.URL()
		node.OutboundType = obSpec.Type
		node.OutboundServer = obSpec.Server
		node.OutboundPort = obSpec.Port
		node.OutboundUser = obSpec.Username
	}
	node.URL = m.buildShareURL(node, isReality, anytlsDomain)
	return node, nil
}

func formatDisplayProtocol(rawProto, transport string, isReality, tlsEnabled bool, host, fileName string) string {
	switch {
	case isReality && (transport == "http" || transport == "h2"):
		return "VLESS-HTTP2-REALITY"
	case isReality:
		return "VLESS-REALITY"
	case rawProto == "hysteria2":
		return "Hysteria2"
	case rawProto == "tuic":
		return "TUIC"
	case rawProto == "shadowsocks":
		return "Shadowsocks"
	case rawProto == "trojan" && host == "":
		return "Trojan"
	case rawProto == "anytls":
		return "AnyTLS"
	case rawProto == "socks":
		return "Socks"
	case rawProto == "direct":
		return "Direct"
	}

	if strings.Contains(fileName, "-TLS-") {
		parts := strings.Split(fileName, "-TLS-")
		if len(parts) > 0 && parts[0] != "" {
			return parts[0] + "-TLS"
		}
	}

	netLabel := strings.ToUpper(transport)
	if netLabel == "" {
		netLabel = "TCP"
	}
	switch rawProto {
	case "vless":
		if host != "" || tlsEnabled {
			return fmt.Sprintf("VLESS-%s-TLS", netLabel)
		}
		return fmt.Sprintf("VLESS-%s", netLabel)
	case "vmess":
		if host != "" || (tlsEnabled && transport != "quic") {
			return fmt.Sprintf("VMess-%s-TLS", netLabel)
		}
		return fmt.Sprintf("VMess-%s", netLabel)
	case "trojan":
		return fmt.Sprintf("Trojan-%s-TLS", netLabel)
	default:
		if rawProto != "" {
			return rawProto
		}
		return "unknown"
	}
}

func (m *NativeManager) buildShareURL(n *Node, isReality bool, anytlsDomain string) string {
	addrHost := formatHostForURL(n.Address)
	switch n.RawProtocol {
	case "vless":
		if isReality {
			netType := "tcp"
			flow := n.Flow
			if n.Network == "http" || n.Network == "h2" {
				netType = "h2"
				flow = ""
			}
			return fmt.Sprintf("vless://%s@%s:%d?encryption=none&security=reality&flow=%s&type=%s&sni=%s&pbk=%s&fp=chrome#nxgate-reality-%s",
				n.UUID, addrHost, n.Port, flow, netType, n.SNI, n.PBK, n.Address)
		}
		if n.Host != "" {
			return fmt.Sprintf("vless://%s@%s:443?encryption=none&security=tls&type=%s&host=%s&path=%s#nxgate-%s-%s",
				n.UUID, n.Host, n.Network, n.Host, n.Path, n.Network, n.Host)
		}
		return fmt.Sprintf("vless://%s@%s:%d?encryption=none&type=%s#nxgate-vless-%s",
			n.UUID, addrHost, n.Port, n.Network, n.Address)

	case "hysteria2":
		pin := m.certSHA256Hex()
		pinPart := ""
		if pin != "" {
			pinPart = "&pinSHA256=" + pin
		}
		return fmt.Sprintf("hysteria2://%s@%s:%d?alpn=h3&insecure=1&allowInsecure=1%s#nxgate-hy2-%s",
			n.Password, addrHost, n.Port, pinPart, n.Address)

	case "tuic":
		return fmt.Sprintf("tuic://%s:%s@%s:%d?alpn=h3&insecure=1&allowInsecure=1&congestion_control=bbr#nxgate-tuic-%s",
			n.UUID, n.Password, addrHost, n.Port, n.Address)

	case "shadowsocks":
		cred := base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf("%s:%s", n.SSMethod, n.Password)))
		return fmt.Sprintf("ss://%s@%s:%d#nxgate-ss-%s", cred, addrHost, n.Port, n.Address)

	case "trojan":
		if n.Host != "" {
			return fmt.Sprintf("trojan://%s@%s:443?encryption=none&security=tls&type=%s&host=%s&path=%s#nxgate-%s-%s",
				n.Password, n.Host, n.Network, n.Host, n.Path, n.Network, n.Host)
		}
		return fmt.Sprintf("trojan://%s@%s:%d?type=tcp&security=tls&insecure=1&allowInsecure=1#nxgate-trojan-%s",
			n.Password, addrHost, n.Port, n.Address)

	case "anytls":
		if anytlsDomain != "" {
			return fmt.Sprintf("anytls://%s@%s:%d#nxgate-anytls-%s", n.Password, anytlsDomain, n.Port, anytlsDomain)
		}
		return fmt.Sprintf("anytls://%s@%s:%d?insecure=1&allowInsecure=1#nxgate-anytls-%s",
			n.Password, addrHost, n.Port, n.Address)

	case "socks":
		cred := base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf("%s:%s", n.Username, n.Password)))
		return fmt.Sprintf("socks://%s@%s:%d#nxgate-socks-%s", cred, addrHost, n.Port, n.Address)

	case "vmess":
		vm := map[string]any{
			"v":    2,
			"ps":   fmt.Sprintf("nxgate-%s-%s", n.Network, n.Address),
			"add":  n.Address,
			"port": strconv.Itoa(n.Port),
			"id":   n.UUID,
			"aid":  "0",
			"net":  n.Network,
			"type": "none",
		}
		if n.Host != "" {
			vm["port"] = "443"
			vm["host"] = n.Host
			vm["path"] = n.Path
			vm["tls"] = "tls"
		} else if n.Network == "http" {
			vm["net"] = "tcp"
			vm["type"] = "http"
		} else if n.Network == "quic" {
			vm["tls"] = "tls"
			vm["alpn"] = "h3"
		}
		b, _ := json.Marshal(vm)
		return "vmess://" + base64.StdEncoding.EncodeToString(b)
	default:
		return ""
	}
}

// AddNode creates a new sing-box inbound JSON atomically, validates via `sing-box check`
// (rolling back on error), and reloads sing-box.
func (m *NativeManager) AddNode(ctx context.Context, protocol, portStr, uuidOrPass, sniOrHost, outboundStr string) (*Node, error) {
	if err := os.MkdirAll(m.ConfDir, 0755); err != nil {
		return nil, fmt.Errorf("create conf dir: %w", err)
	}
	if err := EnsureBaseConfig(m.ConfigPath); err != nil {
		return nil, fmt.Errorf("ensure base config.json: %w", err)
	}

	protoID := normalizeProtocolID(protocol)
	if protoID == "" {
		return nil, fmt.Errorf("不支持的协议类型: %s", protocol)
	}

	obSpec, err := ParseOutboundSpec(outboundStr)
	if err != nil {
		return nil, err
	}

	port, err := m.resolvePort(portStr)
	if err != nil {
		return nil, err
	}

	cred := strings.TrimSpace(uuidOrPass)
	if cred == "" || strings.EqualFold(cred, "auto") {
		cred = ""
	}
	extra := strings.TrimSpace(sniOrHost)
	if extra == "" || strings.EqualFold(extra, "auto") {
		extra = ""
	}

	fileName, doc, err := m.buildNodeDocument(ctx, protoID, port, cred, extra)
	if err != nil {
		return nil, err
	}
	ApplyOutboundToConfig(doc, fileName, obSpec)

	fullPath := filepath.Join(m.ConfDir, fileName)
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := storage.WriteFileAtomic(fullPath, append(data, '\n'), 0644); err != nil {
		return nil, fmt.Errorf("write node config: %w", err)
	}

	if err := m.checkConfig(ctx); err != nil {
		_ = os.Remove(fullPath)
		return nil, fmt.Errorf("sing-box 配置校验未通过 (已自动回滚): %w", err)
	}

	if err := m.RestartService(ctx); err != nil {
		return nil, fmt.Errorf("节点已写入但重启 sing-box 失败: %w", err)
	}

	return m.ParseNodeFile(fullPath)
}

// SetOutbound updates outbound routing for "all" nodes or a single target node atomically,
// validating via `sing-box check` and rolling back any written file on validation error.
func (m *NativeManager) SetOutbound(ctx context.Context, nameOrAll, outboundStr string) (*OutboundResponse, error) {
	if err := EnsureBaseConfig(m.ConfigPath); err != nil {
		return nil, fmt.Errorf("ensure base config.json: %w", err)
	}
	spec, err := ParseOutboundSpec(outboundStr)
	if err != nil {
		return nil, err
	}

	targets, isAll, err := m.resolveTargets(nameOrAll)
	if err != nil {
		return nil, err
	}

	type backup struct {
		path string
		raw  []byte
	}
	backups := make([]backup, 0, len(targets))
	rollback := func() {
		for _, b := range backups {
			_ = storage.WriteFileAtomic(b.path, b.raw, 0644)
		}
	}

	for _, name := range targets {
		fullPath := filepath.Join(m.ConfDir, name)
		orig, err := os.ReadFile(fullPath)
		if err != nil {
			rollback()
			return nil, fmt.Errorf("read %s: %w", name, err)
		}
		backups = append(backups, backup{path: fullPath, raw: orig})

		var doc map[string]any
		if err := json.Unmarshal(orig, &doc); err != nil {
			rollback()
			return nil, fmt.Errorf("parse %s: %w", name, err)
		}
		tag := name
		if inbs, ok := doc["inbounds"].([]any); ok && len(inbs) > 0 {
			if inb0, ok := inbs[0].(map[string]any); ok {
				if t := strField(inb0, "tag"); t != "" {
					tag = t
				}
			}
		}
		ApplyOutboundToConfig(doc, tag, spec)

		updated, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			rollback()
			return nil, err
		}
		if err := storage.WriteFileAtomic(fullPath, append(updated, '\n'), 0644); err != nil {
			rollback()
			return nil, err
		}
	}

	if err := m.checkConfig(ctx); err != nil {
		rollback()
		return nil, fmt.Errorf("sing-box 出站配置校验未通过 (已自动回滚): %w", err)
	}

	if err := m.RestartService(ctx); err != nil {
		return nil, fmt.Errorf("出站已更新但重启 sing-box 失败: %w", err)
	}

	canonicalOutbound := "direct"
	if spec != nil {
		canonicalOutbound = spec.URL()
	}

	if isAll {
		return &OutboundResponse{
			OK:           true,
			Msg:          "已更新全部节点出站出口",
			Outbound:     canonicalOutbound,
			UpdatedCount: len(targets),
			Targets:      targets,
		}, nil
	}

	node, _ := m.ParseNodeFile(filepath.Join(m.ConfDir, targets[0]))
	return &OutboundResponse{
		OK:           true,
		Msg:          "已更新节点出站出口",
		Target:       targets[0],
		Outbound:     canonicalOutbound,
		UpdatedCount: 1,
		Targets:      targets,
		Node:         node,
	}, nil
}

// DeleteNode deletes one node or "all" nodes under ConfDir safely and reloads sing-box.
func (m *NativeManager) DeleteNode(ctx context.Context, nameOrAll string) error {
	targets, _, err := m.resolveTargets(nameOrAll)
	if err != nil {
		return err
	}
	for _, name := range targets {
		if err := os.Remove(filepath.Join(m.ConfDir, name)); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("delete %s: %w", name, err)
		}
	}
	if err := EnsureBaseConfig(m.ConfigPath); err != nil {
		return err
	}
	return m.RestartService(ctx)
}

func (m *NativeManager) resolveTargets(nameOrAll string) ([]string, bool, error) {
	target := strings.TrimSpace(nameOrAll)
	if target == "" {
		return nil, false, fmt.Errorf("缺少目标节点名称")
	}
	if strings.EqualFold(target, "all") {
		files, err := m.listConfFiles()
		if err != nil {
			return nil, true, err
		}
		return files, true, nil
	}
	if strings.ContainsAny(target, `/\`) || strings.Contains(target, "..") {
		return nil, false, fmt.Errorf("非法的节点文件名: %s", target)
	}

	files, err := m.listConfFiles()
	if err != nil {
		return nil, false, err
	}
	candidate := target
	if !strings.HasSuffix(candidate, ".json") {
		candidate += ".json"
	}
	for _, f := range files {
		if f == candidate {
			return []string{f}, false, nil
		}
	}
	lower := strings.ToLower(target)
	for _, f := range files {
		if strings.Contains(strings.ToLower(f), lower) {
			return []string{f}, false, nil
		}
	}
	return nil, false, fmt.Errorf("找不到指定的节点配置文件: %s", candidate)
}

func (m *NativeManager) checkConfig(ctx context.Context) error {
	if m.CheckFunc != nil {
		return m.CheckFunc(ctx)
	}
	if m.CoreBin == "" {
		return nil
	}
	if _, err := os.Stat(m.CoreBin); err != nil {
		return nil
	}
	cCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	// #nosec G204 -- CoreBin, ConfigPath, and ConfDir are fixed manager paths.
	cmd := exec.CommandContext(cCtx, m.CoreBin, "check", "-c", m.ConfigPath, "-C", m.ConfDir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s (%w)", strings.TrimSpace(string(out)), err)
	}
	return nil
}

// RestartService ensures base config.json is valid and restarts sing-box across
// systemd, OpenRC, or direct process execution (Docker / non-systemd).
func (m *NativeManager) RestartService(ctx context.Context) error {
	_ = EnsureBaseConfig(m.ConfigPath)
	if m.ReloadFunc != nil {
		return m.ReloadFunc(ctx)
	}

	rCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	// 1. systemd
	if _, err := exec.LookPath("systemctl"); err == nil {
		if _, statErr := os.Stat("/run/systemd/system"); statErr == nil {
			if err := exec.CommandContext(rCtx, "systemctl", "restart", "sing-box").Run(); err == nil {
				return nil
			}
		}
	}

	// 2. OpenRC
	if _, err := exec.LookPath("rc-service"); err == nil {
		if err := exec.CommandContext(rCtx, "rc-service", "sing-box", "restart").Run(); err == nil {
			return nil
		}
	}

	// 3. Direct process supervision (Docker / container / non-systemd Linux)
	if m.CoreBin == "" {
		return fmt.Errorf("sing-box binary not found")
	}
	if pid := findRunningProcessPID(m.CoreBin); pid > 0 {
		if proc, err := os.FindProcess(pid); err == nil {
			_ = proc.Signal(syscall.SIGTERM)
			time.Sleep(300 * time.Millisecond)
		}
	}
	// #nosec G204 -- CoreBin, ConfigPath, and ConfDir are trusted manager paths.
	cmd := exec.Command(m.CoreBin, "run", "-c", m.ConfigPath, "-C", m.ConfDir)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("spawn sing-box directly: %w", err)
	}
	_ = cmd.Process.Release()
	return nil
}

func (m *NativeManager) resolvePort(portStr string) (int, error) {
	trimmed := strings.TrimSpace(portStr)
	if trimmed != "" && !strings.EqualFold(trimmed, "auto") {
		p, err := strconv.Atoi(trimmed)
		if err != nil || p < 1 || p > 65535 {
			return 0, fmt.Errorf("无效端口号: %s (范围 1-65535)", trimmed)
		}
		return p, nil
	}

	usedPorts := make(map[int]bool)
	if nodes, err := m.ListNodes(context.Background()); err == nil {
		for _, n := range nodes {
			if n.Port > 0 {
				usedPorts[n.Port] = true
			}
		}
	}
	for attempt := 0; attempt < 64; attempt++ {
		nBig, err := rand.Int(rand.Reader, big.NewInt(50000))
		if err != nil {
			continue
		}
		p := 10000 + int(nBig.Int64())
		if usedPorts[p] {
			continue
		}
		ln, err := net.Listen("tcp", fmt.Sprintf(":%d", p))
		if err == nil {
			_ = ln.Close()
			return p, nil
		}
	}
	return 0, fmt.Errorf("自动分配可用端口失败")
}

func normalizeProtocolID(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "reality", "vless-reality", "r":
		return "reality"
	case "rh2", "vless-http2-reality", "vless-h2-reality":
		return "rh2"
	case "hy2", "hysteria2", "hy":
		return "hy2"
	case "tuic", "tuic5":
		return "tuic"
	case "ss", "shadowsocks", "ss2022":
		return "ss"
	case "trojan":
		return "trojan"
	case "anytls":
		return "anytls"
	case "socks", "socks5":
		return "socks"
	case "direct":
		return "direct"
	case "vws", "vless-ws-tls":
		return "vws"
	case "wss", "vmess-ws-tls":
		return "wss"
	case "tws", "trojan-ws-tls":
		return "tws"
	case "vhu", "vless-httpupgrade-tls":
		return "vhu"
	case "hu", "vmess-httpupgrade-tls":
		return "hu"
	case "thu", "trojan-httpupgrade-tls":
		return "thu"
	case "vh2", "vless-h2-tls":
		return "vh2"
	case "h2", "vmess-h2-tls":
		return "h2"
	case "th2", "trojan-h2-tls":
		return "th2"
	case "ws", "vmess-ws":
		return "ws"
	case "tcp", "vmess-tcp":
		return "tcp"
	case "http", "vmess-http":
		return "http"
	case "quic", "vmess-quic":
		return "quic"
	default:
		return ""
	}
}

func isCaddyCDNProtocol(protoID string) bool {
	switch protoID {
	case "vws", "wss", "tws", "vhu", "hu", "thu", "vh2", "h2", "th2":
		return true
	default:
		return false
	}
}

func (m *NativeManager) isCoreAtLeast(ctx context.Context, major, minor int) bool {
	ver := strings.TrimPrefix(strings.TrimSpace(m.coreVersion(ctx)), "v")
	parts := strings.Split(ver, ".")
	if len(parts) < 2 {
		return false
	}
	maj, err1 := strconv.Atoi(parts[0])
	minPart := strings.SplitN(parts[1], "-", 2)[0]
	min, err2 := strconv.Atoi(minPart)
	if err1 != nil || err2 != nil {
		return false
	}
	return maj > major || (maj == major && min >= minor)
}

func (m *NativeManager) buildNodeDocument(ctx context.Context, protoID string, port int, cred, extra string) (string, map[string]any, error) {
	newUUID, err := generateUUIDv4()
	if err != nil {
		return "", nil, err
	}
	if cred == "" {
		cred = newUUID
	}

	makeDoc := func(fileName string, inbound map[string]any, extraOutbounds ...map[string]any) (string, map[string]any, error) {
		inbound["tag"] = fileName
		doc := map[string]any{
			"inbounds": []any{inbound},
		}
		if len(extraOutbounds) > 0 {
			obs := make([]any, 0, len(extraOutbounds))
			for _, o := range extraOutbounds {
				obs = append(obs, o)
			}
			doc["outbounds"] = obs
		}
		return fileName, doc, nil
	}

	switch protoID {
	case "reality", "rh2":
		privKey, pubKey, err := generateRealityKeypair()
		if err != nil {
			return "", nil, err
		}
		sni := extra
		if sni == "" {
			idx, _ := rand.Int(rand.Reader, big.NewInt(int64(len(defaultRealitySNIs))))
			sni = defaultRealitySNIs[idx.Int64()]
		}
		user := map[string]any{"uuid": cred}
		prefix := "VLESS-REALITY"
		inb := map[string]any{
			"type":        "vless",
			"listen":      "::",
			"listen_port": port,
			"tls": map[string]any{
				"enabled":     true,
				"server_name": sni,
				"reality": map[string]any{
					"enabled": true,
					"handshake": map[string]any{
						"server":      sni,
						"server_port": 443,
					},
					"private_key": privKey,
					"short_id":    []string{""},
				},
			},
		}
		if protoID == "rh2" {
			prefix = "VLESS-HTTP2-REALITY"
			inb["transport"] = map[string]any{"type": "http"}
		} else {
			user["flow"] = "xtls-rprx-vision"
		}
		inb["users"] = []any{user}
		return makeDoc(
			fmt.Sprintf("%s-%d.json", prefix, port),
			inb,
			map[string]any{"type": "direct"},
			map[string]any{"tag": "public_key_" + pubKey, "type": "direct"},
		)

	case "hy2":
		if _, err := EnsureSelfSignedTLS(m.TLSCertPath, m.TLSKeyPath); err != nil {
			return "", nil, err
		}
		return makeDoc(fmt.Sprintf("Hysteria2-%d.json", port), map[string]any{
			"type":        "hysteria2",
			"listen":      "::",
			"listen_port": port,
			"users":       []any{map[string]any{"password": cred}},
			"tls": map[string]any{
				"enabled":          true,
				"alpn":             []string{"h3"},
				"key_path":         m.TLSKeyPath,
				"certificate_path": m.TLSCertPath,
			},
		})

	case "tuic":
		if _, err := EnsureSelfSignedTLS(m.TLSCertPath, m.TLSKeyPath); err != nil {
			return "", nil, err
		}
		return makeDoc(fmt.Sprintf("TUIC-%d.json", port), map[string]any{
			"type":               "tuic",
			"listen":             "::",
			"listen_port":        port,
			"users":              []any{map[string]any{"uuid": cred, "password": cred}},
			"congestion_control": "bbr",
			"tls": map[string]any{
				"enabled":          true,
				"alpn":             []string{"h3"},
				"key_path":         m.TLSKeyPath,
				"certificate_path": m.TLSCertPath,
			},
		})

	case "ss":
		method := extra
		if method == "" {
			method = "2022-blake3-aes-128-gcm"
		}
		pass := cred
		if strings.Contains(method, "2022") && cred == newUUID {
			if k, err := generateSS2022Key(method); err == nil {
				pass = k
			}
		}
		return makeDoc(fmt.Sprintf("Shadowsocks-%d.json", port), map[string]any{
			"type":        "shadowsocks",
			"listen":      "::",
			"listen_port": port,
			"method":      method,
			"password":    pass,
		})

	case "trojan":
		if _, err := EnsureSelfSignedTLS(m.TLSCertPath, m.TLSKeyPath); err != nil {
			return "", nil, err
		}
		return makeDoc(fmt.Sprintf("Trojan-%d.json", port), map[string]any{
			"type":        "trojan",
			"listen":      "::",
			"listen_port": port,
			"users":       []any{map[string]any{"password": cred}},
			"tls": map[string]any{
				"enabled":          true,
				"key_path":         m.TLSKeyPath,
				"certificate_path": m.TLSCertPath,
			},
		})

	case "anytls":
		tlsCfg := map[string]any{"enabled": true}
		fileName := fmt.Sprintf("AnyTLS-%d.json", port)
		if extra != "" {
			fileName = fmt.Sprintf("AnyTLS-%s.json", extra)
			if m.isCoreAtLeast(ctx, 1, 14) {
				tlsCfg["certificate_provider"] = map[string]any{"type": "acme", "domain": []string{extra}}
			} else {
				tlsCfg["acme"] = map[string]any{"domain": []string{extra}}
			}
		} else {
			if _, err := EnsureSelfSignedTLS(m.TLSCertPath, m.TLSKeyPath); err != nil {
				return "", nil, err
			}
			tlsCfg["key_path"] = m.TLSKeyPath
			tlsCfg["certificate_path"] = m.TLSCertPath
		}
		return makeDoc(fileName, map[string]any{
			"type":        "anytls",
			"listen":      "::",
			"listen_port": port,
			"users":       []any{map[string]any{"password": cred}},
			"tls":         tlsCfg,
		})

	case "socks":
		user := extra
		if user == "" {
			user = "nxgate"
		}
		return makeDoc(fmt.Sprintf("Socks-%d.json", port), map[string]any{
			"type":        "socks",
			"listen":      "::",
			"listen_port": port,
			"users":       []any{map[string]any{"username": user, "password": cred}},
		})

	case "direct":
		remoteAddr := extra
		remotePort := 443
		if remoteAddr == "" {
			remoteAddr = "1.1.1.1"
		}
		if h, pStr, err := net.SplitHostPort(remoteAddr); err == nil {
			if p, err := strconv.Atoi(pStr); err == nil && p > 0 && p <= 65535 {
				remoteAddr = h
				remotePort = p
			}
		}
		return makeDoc(fmt.Sprintf("Direct-%d.json", port), map[string]any{
			"type":             "direct",
			"listen":           "::",
			"listen_port":      port,
			"override_address": remoteAddr,
			"override_port":    remotePort,
		})

	case "ws", "tcp", "http", "quic":
		inb := map[string]any{
			"type":        "vmess",
			"listen":      "::",
			"listen_port": port,
			"users":       []any{map[string]any{"uuid": cred}},
		}
		switch protoID {
		case "ws":
			inb["transport"] = map[string]any{
				"type":                   "ws",
				"early_data_header_name": "Sec-WebSocket-Protocol",
			}
		case "http":
			inb["transport"] = map[string]any{"type": "http"}
		case "quic":
			if _, err := EnsureSelfSignedTLS(m.TLSCertPath, m.TLSKeyPath); err != nil {
				return "", nil, err
			}
			inb["tls"] = map[string]any{
				"enabled":          true,
				"alpn":             []string{"h3"},
				"key_path":         m.TLSKeyPath,
				"certificate_path": m.TLSCertPath,
			}
			inb["transport"] = map[string]any{"type": "quic"}
		}
		return makeDoc(fmt.Sprintf("VMess-%s-%d.json", strings.ToUpper(protoID), port), inb)

	case "vws", "wss", "tws", "vhu", "hu", "thu", "vh2", "h2", "th2":
		host := extra
		if host == "" {
			return "", nil, fmt.Errorf("协议 %s 需要提供有效的域名 (host)", protoID)
		}
		path := "/" + newUUID
		rawProto := "vmess"
		label := "VMess"
		user := map[string]any{"uuid": cred}
		switch protoID {
		case "vws", "vhu", "vh2":
			rawProto = "vless"
			label = "VLESS"
		case "tws", "thu", "th2":
			rawProto = "trojan"
			label = "Trojan"
			user = map[string]any{"password": cred}
		}
		transportType := "ws"
		trLabel := "WS"
		if strings.HasSuffix(protoID, "hu") {
			transportType = "httpupgrade"
			trLabel = "HTTPUpgrade"
		} else if strings.HasSuffix(protoID, "h2") {
			transportType = "http"
			trLabel = "H2"
		}
		tr := map[string]any{
			"type":    transportType,
			"path":    path,
			"headers": map[string]any{"host": host},
		}
		if transportType == "ws" {
			tr["early_data_header_name"] = "Sec-WebSocket-Protocol"
		}
		inb := map[string]any{
			"type":        rawProto,
			"listen":      "127.0.0.1",
			"listen_port": port,
			"users":       []any{user},
			"transport":   tr,
		}
		if trLabel == "H2" {
			if _, err := EnsureSelfSignedTLS(m.TLSCertPath, m.TLSKeyPath); err != nil {
				return "", nil, err
			}
			inb["tls"] = map[string]any{
				"enabled":          true,
				"key_path":         m.TLSKeyPath,
				"certificate_path": m.TLSCertPath,
			}
		}
		return makeDoc(fmt.Sprintf("%s-%s-TLS-%s.json", label, trLabel, host), inb)
	}
	return "", nil, fmt.Errorf("未支持的协议类型: %s", protoID)
}

func generateUUIDv4() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

func generateRealityKeypair() (string, string, error) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	privB64 := base64.RawURLEncoding.EncodeToString(priv.Bytes())
	pubB64 := base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes())
	return privB64, pubB64, nil
}

func deriveRealityPublicKey(privB64 string) (string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(privB64))
	if err != nil {
		raw, err = base64.URLEncoding.DecodeString(strings.TrimSpace(privB64))
		if err != nil {
			return "", err
		}
	}
	priv, err := ecdh.X25519().NewPrivateKey(raw)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()), nil
}

func generateSS2022Key(method string) (string, error) {
	size := 32
	if strings.Contains(method, "128") {
		size = 16
	}
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(buf), nil
}

// EnsureSelfSignedTLS creates an ECDSA P-256 self-signed certificate & private key
// atomically if missing, and returns the certificate's uppercase SHA-256 fingerprint.
func EnsureSelfSignedTLS(certPath, keyPath string) (string, error) {
	if certPath == "" || keyPath == "" {
		return "", fmt.Errorf("missing tls cert or key path")
	}
	if certPEM, err := os.ReadFile(certPath); err == nil {
		if _, kErr := os.Stat(keyPath); kErr == nil {
			if fp, fpErr := certPEMFingerprint(certPEM); fpErr == nil {
				return fp, nil
			}
		}
	}

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", err
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return "", err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "nxgate.local"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(10 * 365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"nxgate.local", "localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return "", err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return "", err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})

	if err := storage.WriteFileAtomic(certPath, certPEM, 0644); err != nil {
		return "", err
	}
	if err := storage.WriteFileAtomic(keyPath, keyPEM, 0600); err != nil {
		return "", err
	}
	sum := sha256.Sum256(der)
	return strings.ToUpper(hex.EncodeToString(sum[:])), nil
}

func certPEMFingerprint(certPEM []byte) (string, error) {
	block, _ := pem.Decode(certPEM)
	if block == nil {
		return "", fmt.Errorf("invalid pem certificate")
	}
	sum := sha256.Sum256(block.Bytes)
	return strings.ToUpper(hex.EncodeToString(sum[:])), nil
}

func (m *NativeManager) certSHA256Hex() string {
	if m.TLSCertPath == "" {
		return ""
	}
	raw, err := os.ReadFile(m.TLSCertPath)
	if err != nil {
		return ""
	}
	fp, _ := certPEMFingerprint(raw)
	return fp
}

func strField(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return v
}

func boolField(m map[string]any, key string) bool {
	v, _ := m[key].(bool)
	return v
}

func intField(m map[string]any, key string) int {
	switch v := m[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	default:
		return 0
	}
}

func firstStringInSlice(raw any) string {
	if s, ok := raw.(string); ok {
		return s
	}
	if arr, ok := raw.([]any); ok && len(arr) > 0 {
		if s, ok := arr[0].(string); ok {
			return s
		}
	}
	return ""
}
