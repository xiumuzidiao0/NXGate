package singbox

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"

	"aimili-vpngate-go/pkg/storage"
)

// OutboundSpec represents a validated upstream proxy exit for a sing-box inbound node.
// A nil *OutboundSpec represents direct VPS egress.
type OutboundSpec struct {
	Type     string // "socks" or "http"
	Server   string
	Port     int
	Username string
	Password string
}

// ParseOutboundSpec parses direct/none or proxy URLs such as:
//   - "direct", "none", "default", "null", ""
//   - "127.0.0.1:7928"
//   - "socks5://user:pass@127.0.0.1:7928"
//   - "http://user:pass@[::1]:8080"
func ParseOutboundSpec(raw string) (*OutboundSpec, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	switch strings.ToLower(trimmed) {
	case "direct", "none", "default", "null":
		return nil, nil
	}

	rawURL := trimmed
	if !strings.Contains(rawURL, "://") {
		rawURL = "socks5://" + rawURL
	}

	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("无效的出站地址格式: %s", raw)
	}

	var obType string
	switch strings.ToLower(u.Scheme) {
	case "socks", "socks5":
		obType = "socks"
	case "http", "https":
		obType = "http"
	default:
		return nil, fmt.Errorf("不支持的出站协议类型: %s (仅支持 socks5 / http 或 direct)", u.Scheme)
	}

	host, portStr, err := net.SplitHostPort(u.Host)
	if err != nil || strings.TrimSpace(host) == "" {
		return nil, fmt.Errorf("无效的出站地址格式: %s (需要 host:port)", raw)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return nil, fmt.Errorf("无效的出站端口: %s (端口范围 1-65535)", portStr)
	}

	var user, pass string
	if u.User != nil {
		user = u.User.Username()
		pass, _ = u.User.Password()
	}

	return &OutboundSpec{
		Type:     obType,
		Server:   host,
		Port:     port,
		Username: user,
		Password: pass,
	}, nil
}

// URL formats the outbound spec into the canonical string consumed by WebUI/Android/sync checks.
func (s *OutboundSpec) URL() string {
	if s == nil || s.Server == "" || s.Port <= 0 {
		return "direct"
	}
	scheme := s.Type
	if scheme == "" || scheme == "socks" {
		scheme = "socks5"
	}
	hostPort := net.JoinHostPort(s.Server, strconv.Itoa(s.Port))
	if s.Username != "" {
		return fmt.Sprintf("%s://%s:%s@%s", scheme, s.Username, s.Password, hostPort)
	}
	return fmt.Sprintf("%s://%s", scheme, hostPort)
}

// ApplyOutboundToConfig patches a parsed sing-box inbound config document in-place so the
// given inboundTag routes either through spec (via tag "out-<inboundTag>") or "direct",
// preserving all unrelated outbounds (such as REALITY "public_key_*" markers) and rules.
func ApplyOutboundToConfig(doc map[string]any, inboundTag string, spec *OutboundSpec) {
	if doc == nil {
		return
	}
	outTag := "out-" + inboundTag

	// 1. Rebuild outbounds, keeping non-"out-*" entries intact (e.g. direct & public_key_*).
	var existingOutbounds []any
	if rawOut, ok := doc["outbounds"].([]any); ok {
		for _, item := range rawOut {
			m, ok := item.(map[string]any)
			if !ok {
				existingOutbounds = append(existingOutbounds, item)
				continue
			}
			tag, _ := m["tag"].(string)
			if strings.HasPrefix(tag, "out-") {
				continue
			}
			existingOutbounds = append(existingOutbounds, m)
		}
	}

	targetOutboundTag := "direct"
	if spec != nil && spec.Server != "" && spec.Port > 0 {
		ob := map[string]any{
			"tag":         outTag,
			"type":        spec.Type,
			"server":      spec.Server,
			"server_port": spec.Port,
		}
		if spec.Type == "socks" {
			ob["version"] = "5"
		}
		if spec.Username != "" {
			ob["username"] = spec.Username
		}
		if spec.Password != "" {
			ob["password"] = spec.Password
		}
		existingOutbounds = append(existingOutbounds, ob)
		targetOutboundTag = outTag
	}
	if len(existingOutbounds) > 0 {
		doc["outbounds"] = existingOutbounds
	} else {
		delete(doc, "outbounds")
	}

	// 2. Rebuild route.rules, replacing any existing rule bound to inboundTag.
	routeMap, _ := doc["route"].(map[string]any)
	if routeMap == nil {
		routeMap = map[string]any{}
	}
	var keptRules []any
	if rawRules, ok := routeMap["rules"].([]any); ok {
		for _, item := range rawRules {
			rm, ok := item.(map[string]any)
			if !ok {
				keptRules = append(keptRules, item)
				continue
			}
			if ruleMatchesInbound(rm, inboundTag) {
				continue
			}
			keptRules = append(keptRules, rm)
		}
	}
	keptRules = append(keptRules, map[string]any{
		"inbound":  []string{inboundTag},
		"outbound": targetOutboundTag,
	})
	routeMap["rules"] = keptRules
	doc["route"] = routeMap
}

func ruleMatchesInbound(rule map[string]any, inboundTag string) bool {
	switch v := rule["inbound"].(type) {
	case string:
		return v == inboundTag
	case []string:
		for _, s := range v {
			if s == inboundTag {
				return true
			}
		}
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok && s == inboundTag {
				return true
			}
		}
	}
	return false
}

// EnsureBaseConfig ensures configPath exists with a valid "direct" outbound and route.final="direct".
func EnsureBaseConfig(configPath string) error {
	if configPath == "" {
		return fmt.Errorf("empty sing-box config path")
	}

	doc := map[string]any{}
	dirty := false

	raw, err := os.ReadFile(configPath)
	if err != nil {
		if !os.IsNotExist(err) {
			return err
		}
		doc = map[string]any{
			"log": map[string]any{
				"level":     "info",
				"timestamp": true,
			},
			"dns": map[string]any{},
			"outbounds": []any{
				map[string]any{"tag": "direct", "type": "direct"},
			},
			"route": map[string]any{
				"final": "direct",
			},
		}
		dirty = true
	} else {
		if err := json.Unmarshal(raw, &doc); err != nil {
			return fmt.Errorf("parse base sing-box config.json: %w", err)
		}
		hasDirect := false
		outbounds, _ := doc["outbounds"].([]any)
		for _, item := range outbounds {
			if m, ok := item.(map[string]any); ok {
				if tag, _ := m["tag"].(string); tag == "direct" {
					hasDirect = true
					break
				}
			}
		}
		if !hasDirect {
			directObj := map[string]any{"tag": "direct", "type": "direct"}
			doc["outbounds"] = append([]any{directObj}, outbounds...)
			dirty = true
		}

		routeMap, _ := doc["route"].(map[string]any)
		if routeMap == nil {
			routeMap = map[string]any{}
		}
		if finalTag, _ := routeMap["final"].(string); finalTag != "direct" {
			routeMap["final"] = "direct"
			doc["route"] = routeMap
			dirty = true
		}
	}

	if !dirty {
		return nil
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return storage.WriteFileAtomic(configPath, append(data, '\n'), 0644)
}
