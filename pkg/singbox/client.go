package singbox

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const defaultStatusCacheTTL = 5 * time.Second

type Client struct {
	binaryPath     string
	native         *NativeManager
	statusMu       sync.Mutex
	cachedStatus   *StatusResponse
	cachedAt       time.Time
	statusCacheTTL time.Duration
}

type ProtocolInfo struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Category    string   `json:"category,omitempty"`
	Recommended bool     `json:"recommended"`
	Transport   string   `json:"transport"`
	TLS         string   `json:"tls"`
	Description string   `json:"description"`
	Args        []string `json:"args"`
}

type ProtocolsResponse struct {
	OK        bool           `json:"ok"`
	Protocols []ProtocolInfo `json:"protocols"`
}

type Node struct {
	Name           string `json:"name"`
	Tag            string `json:"tag"`
	Protocol       string `json:"protocol"`
	RawProtocol    string `json:"raw_protocol"`
	Network        string `json:"network"`
	Port           int    `json:"port"`
	Address        string `json:"address"`
	UUID           string `json:"uuid"`
	Password       string `json:"password"`
	Username       string `json:"username"`
	SSMethod       string `json:"ss_method"`
	SNI            string `json:"sni"`
	Host           string `json:"host"`
	Path           string `json:"path"`
	PBK            string `json:"pbk"`
	Flow           string `json:"flow"`
	Outbound       string `json:"outbound"`
	OutboundType   string `json:"outbound_type"`
	OutboundServer string `json:"outbound_server"`
	OutboundPort   int    `json:"outbound_port"`
	OutboundUser   string `json:"outbound_user"`
	URL            string `json:"url"`
}

type NodesResponse struct {
	OK    bool   `json:"ok"`
	Count int    `json:"count"`
	Nodes []Node `json:"nodes"`
	Error string `json:"error,omitempty"`
}

type SingleNodeResponse struct {
	OK     bool   `json:"ok"`
	Msg    string `json:"msg,omitempty"`
	Target string `json:"target,omitempty"`
	Node   *Node  `json:"node,omitempty"`
	Error  string `json:"error,omitempty"`
}

type OutboundResponse struct {
	OK           bool     `json:"ok"`
	Msg          string   `json:"msg,omitempty"`
	Outbound     string   `json:"outbound,omitempty"`
	Target       string   `json:"target,omitempty"`
	UpdatedCount int      `json:"updated_count,omitempty"`
	Targets      []string `json:"targets,omitempty"`
	Node         *Node    `json:"node,omitempty"`
	Error        string   `json:"error,omitempty"`
}

type SubResponse struct {
	OK           bool     `json:"ok"`
	Enabled      bool     `json:"enabled"`
	SubURL            string   `json:"sub_url,omitempty"`
	ClashSubURL       string   `json:"clash_sub_url,omitempty"`
	SubHost           string   `json:"sub_host,omitempty"`
	EffectiveSubHost  string   `json:"effective_sub_host,omitempty"`
	SubHostSource     string   `json:"sub_host_source,omitempty"`
	Port              int      `json:"port,omitempty"`
	Token        string   `json:"token,omitempty"`
	Filename     string   `json:"filename,omitempty"`
	NodeCount         int      `json:"node_count"`
	Nodes             []string `json:"nodes"`
	AgeEncryptEnabled bool     `json:"age_encrypt_enabled,omitempty"`
	AgePublicKey      string   `json:"age_public_key,omitempty"`
	CaddyRunning      bool     `json:"caddy_running"`
	Msg          string   `json:"msg,omitempty"`
	Error        string   `json:"error,omitempty"`
}

type StatusResponse struct {
	OK   bool `json:"ok"`
	Core struct {
		Name          string `json:"name"`
		Version       string `json:"version"`
		ScriptVersion string `json:"script_version"`
		Running       bool   `json:"running"`
		PID           int    `json:"pid"`
	} `json:"core"`
	Caddy struct {
		Running bool   `json:"running"`
		PID     int    `json:"pid"`
		Version string `json:"version"`
	} `json:"caddy"`
	NodeCount           int    `json:"node_count"`
	SubscriptionEnabled bool   `json:"subscription_enabled"`
	Installed           bool   `json:"installed"`
	BinaryPath          string `json:"binary_path"`
	Error               string `json:"error,omitempty"`
}

// NewNativeClient creates a Client backed directly by a Go NativeManager with no Bash CLI dependency.
func NewNativeClient(nm *NativeManager) *Client {
	bin := ""
	if nm != nil {
		bin = nm.CoreBin
	}
	return &Client{
		binaryPath: bin,
		native:     nm,
	}
}

func NewClient() *Client {
	var candidates []string

	customCLI := strings.TrimSpace(os.Getenv("SINGBOX_CLI"))
	if customCLI != "" {
		candidates = append(candidates, customCLI)
	}

	// 1. System installed binaries / wrappers
	candidates = append(candidates,
		"/usr/local/bin/sing-box",
		"/usr/bin/sing-box",
		"/etc/sing-box/sh/sing-box.sh",
	)

	// 2. Project local development scripts (e.g. running from repo or binary directory)
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(wd, "scripts/singbox/sing-box.sh"),
			filepath.Join(wd, "../scripts/singbox/sing-box.sh"),
			filepath.Join(wd, "../../scripts/singbox/sing-box.sh"),
		)
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "scripts/singbox/sing-box.sh"),
			filepath.Join(exeDir, "../scripts/singbox/sing-box.sh"),
		)
	}

	// 3. User home legacy fallback
	if home := os.Getenv("HOME"); home != "" {
		candidates = append(candidates, filepath.Join(home, "sing-box/sing-box.sh"))
	}

	resolvedCLI := "/usr/local/bin/sing-box"
	for _, p := range candidates {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			resolvedCLI = p
			break
		}
	}

	var nm *NativeManager
	// Respect explicit SINGBOX_CLI override (custom wrapper / test fixture) and SINGBOX_USE_LEGACY_CLI=1.
	if customCLI == "" && os.Getenv("SINGBOX_USE_LEGACY_CLI") != "1" {
		cand := NewNativeManager("", "")
		if cand.IsInstalled() {
			nm = cand
		}
	}

	return &Client{
		binaryPath: resolvedCLI,
		native:     nm,
	}
}

func (c *Client) hasLegacyCLI() bool {
	if c.binaryPath == "" {
		return false
	}
	fi, err := os.Stat(c.binaryPath)
	return err == nil && !fi.IsDir() && isShellScriptFile(c.binaryPath)
}

func (c *Client) IsInstalled() bool {
	if c.native != nil && c.native.IsInstalled() {
		return true
	}
	if _, err := os.Stat(c.binaryPath); err == nil {
		return true
	}
	_, err := exec.LookPath("sing-box")
	return err == nil
}

func (c *Client) execAPI(ctx context.Context, args ...string) ([]byte, error) {
	cmdArgs := append([]string{"api"}, args...)
	// #nosec G204 -- no shell is used; the binary is resolved from a fixed allowlist.
	cmd := exec.CommandContext(ctx, c.binaryPath, cmdArgs...)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		errText := strings.TrimSpace(stderr.String())
		if errText == "" {
			errText = strings.TrimSpace(stdout.String())
		}
		if errText == "" {
			errText = err.Error()
		}
		return nil, fmt.Errorf("%s (exit code %v)", errText, cmd.ProcessState.ExitCode())
	}

	return stdout.Bytes(), nil
}

func (c *Client) InvalidateStatusCache() {
	c.statusMu.Lock()
	c.cachedStatus = nil
	c.cachedAt = time.Time{}
	c.statusMu.Unlock()
}

// SetServerAddr updates the preferred host/IP override used by the native sing-box manager
// when generating share links. Passing an empty string reverts to automatic detection.
func (c *Client) SetServerAddr(addr string) {
	if c == nil || c.native == nil {
		return
	}
	c.native.SetServerAddr(addr)
}

func (c *Client) effectiveStatusCacheTTL() time.Duration {
	if c.statusCacheTTL > 0 {
		return c.statusCacheTTL
	}
	return defaultStatusCacheTTL
}

func (c *Client) GetStatus(ctx context.Context) (*StatusResponse, error) {
	var resp StatusResponse
	if !c.IsInstalled() {
		c.InvalidateStatusCache()
		resp.OK = true
		resp.Installed = false
		resp.BinaryPath = c.binaryPath
		resp.Core.Name = "sing-box"
		resp.Core.Version = "not installed"
		return &resp, nil
	}

	ttl := c.effectiveStatusCacheTTL()
	c.statusMu.Lock()
	if c.cachedStatus != nil && time.Since(c.cachedAt) < ttl {
		cp := *c.cachedStatus
		c.statusMu.Unlock()
		return &cp, nil
	}
	c.statusMu.Unlock()

	ctxTimeout, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()

	if c.native != nil {
		nativeResp, err := c.native.GetStatus(ctxTimeout)
		if err != nil {
			return nil, err
		}
		resp = *nativeResp
	} else {
		data, err := c.execAPI(ctxTimeout, "status")
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &resp); err != nil {
			return nil, fmt.Errorf("failed to parse status json: %w", err)
		}
		resp.Installed = true
		resp.BinaryPath = c.binaryPath
	}

	cp := resp
	c.statusMu.Lock()
	c.cachedStatus = &cp
	c.cachedAt = time.Now()
	c.statusMu.Unlock()

	return &resp, nil
}

func (c *Client) GetProtocols(ctx context.Context) ([]ProtocolInfo, error) {
	if c.native != nil || !c.IsInstalled() {
		return DefaultProtocols(), nil
	}

	ctxTimeout, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	data, err := c.execAPI(ctxTimeout, "protocols")
	if err != nil {
		return DefaultProtocols(), nil
	}

	var resp ProtocolsResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return DefaultProtocols(), nil
	}

	if len(resp.Protocols) == 0 {
		return DefaultProtocols(), nil
	}

	return resp.Protocols, nil
}

func (c *Client) ListNodes(ctx context.Context) ([]Node, error) {
	if !c.IsInstalled() {
		return []Node{}, nil
	}
	if c.native != nil {
		return c.native.ListNodes(ctx)
	}

	ctxTimeout, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	data, err := c.execAPI(ctxTimeout, "list")
	if err != nil {
		return nil, err
	}

	var resp NodesResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("failed to parse nodes list json: %w", err)
	}

	return resp.Nodes, nil
}

func (c *Client) AddNode(ctx context.Context, protocol, port, uuidOrPass, sniOrHost, outbound string) (*Node, error) {
	defer c.InvalidateStatusCache()
	if port == "" {
		port = "auto"
	}
	if uuidOrPass == "" {
		uuidOrPass = "auto"
	}
	if sniOrHost == "" {
		sniOrHost = "auto"
	}

	if c.native != nil {
		protoID := normalizeProtocolID(protocol)
		// Preserve legacy Caddy auto-TLS provisioning for CDN domain protocols when Caddy is present.
		useLegacyCaddy := isCaddyCDNProtocol(protoID) && c.hasLegacyCLI()
		if useLegacyCaddy {
			if _, err := os.Stat("/etc/caddy"); err != nil {
				useLegacyCaddy = false
			}
		}
		if !useLegacyCaddy {
			return c.native.AddNode(ctx, protocol, port, uuidOrPass, sniOrHost, outbound)
		}
	}

	ctxTimeout, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	pLower := strings.ToLower(protocol)
	args := []string{"add", protocol, port, uuidOrPass}
	if strings.Contains(pLower, "reality") || strings.HasPrefix(pLower, "r") {
		if sniOrHost == "" {
			sniOrHost = "auto"
		}
		args = append(args, sniOrHost)
	} else if sniOrHost != "" && sniOrHost != "auto" {
		args = append(args, sniOrHost)
	}

	if outbound != "" {
		args = append(args, "--outbound", outbound)
	}

	data, err := c.execAPI(ctxTimeout, args...)
	if err != nil {
		return nil, err
	}

	var resp SingleNodeResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("failed to parse add node response: %w", err)
	}

	if !resp.OK {
		return nil, fmt.Errorf("add node failed: %s", resp.Error)
	}

	return resp.Node, nil
}

func (c *Client) SetOutbound(ctx context.Context, nameOrAll, outbound string) (*OutboundResponse, error) {
	defer c.InvalidateStatusCache()
	if nameOrAll == "" {
		nameOrAll = "all"
	}
	if outbound == "" {
		outbound = "direct"
	}
	if c.native != nil {
		return c.native.SetOutbound(ctx, nameOrAll, outbound)
	}

	ctxTimeout, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	data, err := c.execAPI(ctxTimeout, "outbound", nameOrAll, outbound)
	if err != nil {
		return nil, err
	}

	var resp OutboundResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("failed to parse outbound response: %w", err)
	}

	if !resp.OK {
		return nil, fmt.Errorf("set outbound failed: %s", resp.Error)
	}

	return &resp, nil
}

func (c *Client) DeleteNode(ctx context.Context, nameOrAll string) error {
	defer c.InvalidateStatusCache()
	if c.native != nil {
		return c.native.DeleteNode(ctx, nameOrAll)
	}
	ctxTimeout, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	data, err := c.execAPI(ctxTimeout, "del", nameOrAll)
	if err != nil {
		return err
	}

	var resp struct {
		OK    bool   `json:"ok"`
		Error string `json:"error,omitempty"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return fmt.Errorf("failed to parse del response: %w", err)
	}

	if !resp.OK {
		return fmt.Errorf("delete node failed: %s", resp.Error)
	}

	return nil
}

func (c *Client) RestartService(ctx context.Context) error {
	defer c.InvalidateStatusCache()
	if c.native != nil {
		return c.native.RestartService(ctx)
	}
	ctxTimeout, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	// 1. Try API restart first
	if _, err := c.execAPI(ctxTimeout, "restart"); err == nil {
		return nil
	}

	// 2. Fallback to systemctl restart
	cmd := exec.CommandContext(ctxTimeout, "systemctl", "restart", "sing-box")
	if err := cmd.Run(); err == nil {
		return nil
	}

	return fmt.Errorf("failed to restart sing-box via both API and systemctl")
}
