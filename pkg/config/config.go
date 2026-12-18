package config

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

var ErrInvalidSettings = errors.New("invalid settings")

const (
	DefaultNodeHotPoolSize     = 250
	MinNodeHotPoolSize         = 50
	MaxNodeHotPoolSize         = 5000
	DefaultNodeStoreMaxSize    = 600
	MinNodeStoreMaxSize        = 200
	MaxNodeStoreMaxSize        = 10000
	DefaultNodeMinPerCountry   = 3
	MaxNodeMinPerCountry       = 50
	DefaultNodeMajorCountryCap = 40
	MaxNodeMajorCountryCap     = 500
)

type Config struct {
	mu sync.RWMutex

	// API & Mirror sources
	ApiURL    string
	MirrorURL string

	// Web UI settings
	UIHost     string
	UIPort     int
	UIPath     string
	UIUsername string
	UIPassword string
	SubToken   string // 专属随机安全订阅 Token / 路径
	SubHost    string // 可选自定义订阅绑定域名或 IP（留空则自动获取公网 IP）

	// age 订阅安全加密
	AgeEncryptEnabled bool
	AgePublicKey      string

	// Proxy gateway settings
	ProxyHost                 string
	ProxyPort                 int
	ProxyUser                 string
	ProxyPass                 string
	ProxyMaxConnections       int
	ProxyGlobalMaxConnections int
	proxyActive               int
	proxyRejected             uint64

	// Intervals & Limits
	FetchInterval       time.Duration
	CheckInterval       time.Duration
	MaxScanRows         int
	NodeHotPoolSize     int
	NodeStoreMaxSize    int
	NodeMinPerCountry   int
	NodeMajorCountryCap int
	DiscoveryCountries  []string

	// 自动轮换策略
	AutoRotateMinutes int    // 0 = 禁用, > 0 轮换周期分钟
	AutoRotateIPType  string // all / residential / hosting

	// Telegram 机器人告警与远程交互
	TelegramBotToken string
	TelegramChatID   string

	// OpenVPN parameters
	OpenVPNCommand  string
	OpenVPNAuthUser string
	OpenVPNAuthPass string

	// Data directory
	DataDir string
}

type SettingsDTO struct {
	ProxyGlobalMaxConnections *int     `json:"proxy_global_max_connections,omitempty"`
	UIPort                    int      `json:"ui_port"`
	UIPath                    string   `json:"ui_path"`
	UIUsername                string   `json:"ui_username"`
	UIPassword                string   `json:"ui_password,omitempty"`
	SubToken                  string   `json:"sub_token,omitempty"`
	SubHost                   string   `json:"sub_host"`
	AgeEncryptEnabled         bool     `json:"age_encrypt_enabled"`
	AgePublicKey              string   `json:"age_public_key"`
	ProxyPort                 int      `json:"proxy_port"`
	ProxyUser                 string   `json:"proxy_user"`
	ProxyPass                 string   `json:"proxy_pass,omitempty"`
	NodeHotPoolSize           *int     `json:"node_hot_pool_size,omitempty"`
	NodeStoreMaxSize          *int     `json:"node_store_max_size,omitempty"`
	NodeMinPerCountry         *int     `json:"node_min_per_country,omitempty"`
	NodeMajorCountryCap       *int     `json:"node_major_country_cap,omitempty"`
	AutoRotateMinutes         int      `json:"auto_rotate_minutes"`
	AutoRotateIPType          string   `json:"auto_rotate_ip_type"`
	DiscoveryCountries        []string `json:"discovery_countries"`
	TelegramBotToken          string   `json:"telegram_bot_token"`
	TelegramChatID            string   `json:"telegram_chat_id"`
}

func getEnv(key, defaultVal string, fallbackKeys ...string) string {
	val := os.Getenv(key)
	if val != "" {
		return strings.TrimSpace(val)
	}
	for _, fb := range fallbackKeys {
		if fbVal := os.Getenv(fb); fbVal != "" {
			return strings.TrimSpace(fbVal)
		}
	}
	return defaultVal
}

func getEnvInt(key string, defaultVal, minVal, maxVal int, fallbackKeys ...string) int {
	raw := os.Getenv(key)
	if raw == "" {
		for _, fb := range fallbackKeys {
			if fbVal := os.Getenv(fb); fbVal != "" {
				raw = fbVal
				break
			}
		}
	}
	if raw == "" {
		return defaultVal
	}
	val, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return defaultVal
	}
	if minVal != 0 || maxVal != 0 {
		if val < minVal {
			return minVal
		}
		if val > maxVal {
			return maxVal
		}
	}
	return val
}

// getEnvLimit parses a configurable capacity limit supporting -1, 0, or "unlimited" as unlimited (-1).
func getEnvLimit(key string, defaultVal, minVal, maxVal int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return defaultVal
	}
	if raw == "-1" || raw == "0" || strings.EqualFold(raw, "unlimited") {
		return -1
	}
	val, err := strconv.Atoi(raw)
	if err != nil {
		return defaultVal
	}
	if val < minVal {
		return minVal
	}
	if val > maxVal {
		return maxVal
	}
	return val
}

func randomSecretPath() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "nxgate"
	}
	return hex.EncodeToString(b)
}

func randomAlphaNumeric(length int) string {
	const charset = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, length)
	if _, err := rand.Read(b); err != nil {
		return "proxy" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	for i := range b {
		b[i] = charset[int(b[i])%len(charset)]
	}
	return string(b)
}

func LoadConfig() *Config {
	dataDir := getEnv("DATA_DIR", "data")
	_ = os.MkdirAll(dataDir, 0700)
	// #nosec G302 -- 0700 is restrictive for a directory that contains config and credential files.
	_ = os.Chmod(dataDir, 0700)

	// Persisted UI settings take precedence over bootstrap environment values.
	var persisted *SettingsDTO
	saved, err := os.ReadFile(filepath.Join(dataDir, "settings.json"))
	if err == nil {
		var dto SettingsDTO
		if err := json.Unmarshal(saved, &dto); err != nil {
			panic(fmt.Errorf("invalid persisted settings: %w", err))
		}
		userEmpty := strings.TrimSpace(dto.UIUsername) == ""
		passEmpty := strings.TrimSpace(dto.UIPassword) == ""
		if userEmpty != passEmpty {
			panic("persisted settings must contain nonempty UI credentials or leave both empty to disable auth")
		}
		persisted = &dto
	} else if !os.IsNotExist(err) {
		panic(fmt.Errorf("read persisted settings: %w", err))
	}
	uiUsername := ""
	if persisted != nil {
		uiUsername = strings.TrimSpace(persisted.UIUsername)
	} else if envUser, uiUserSet := os.LookupEnv("UI_USERNAME"); uiUserSet {
		uiUsername = strings.TrimSpace(envUser)
	} else {
		uiUsername = "admin"
	}

	uiPassword := ""
	if persisted != nil {
		uiPassword = persisted.UIPassword
	} else if passVal, passSet := os.LookupEnv("UI_PASSWORD"); passSet {
		uiPassword = strings.TrimSpace(passVal)
	} else {
		uiPassword = initialUIPassword(dataDir)
	}

	uiPath := ""
	if persisted != nil {
		uiPath = strings.Trim(strings.TrimSpace(persisted.UIPath), "/")
	} else {
		envPath, uiPathSet := os.LookupEnv("UI_PATH")
		if !uiPathSet {
			envPath, uiPathSet = os.LookupEnv("ADMIN_SECRET_PATH")
		}
		if uiPathSet {
			uiPath = strings.Trim(strings.TrimSpace(envPath), "/")
		} else {
			// Check if saved before
			secretFile := filepath.Join(dataDir, "admin_path.txt")
			// #nosec G304 -- path is rooted in the operator-controlled data directory.
			if data, err := os.ReadFile(secretFile); err == nil && len(strings.TrimSpace(string(data))) > 0 {
				uiPath = strings.TrimSpace(string(data))
			} else {
				uiPath = randomSecretPath()
				_ = os.WriteFile(secretFile, []byte(uiPath), 0600)
				_ = os.Chmod(secretFile, 0600)
			}
			uiPath = strings.Trim(uiPath, "/")
		}
	}

	subToken := getEnv("SUB_TOKEN", "")
	subHost := ""
	if rawSubHost := getEnv("SUB_HOST", ""); rawSubHost != "" {
		if norm, err := NormalizeSubHost(rawSubHost); err == nil {
			subHost = norm
		}
	}
	if subToken == "" {
		subTokenFile := filepath.Join(dataDir, "sub_token.txt")
		// #nosec G304 -- path is rooted in the operator-controlled data directory.
		if data, err := os.ReadFile(subTokenFile); err == nil && len(strings.TrimSpace(string(data))) > 0 {
			subToken = strings.TrimSpace(string(data))
		} else {
			// Check /etc/sing-box/sub.json if token exists
			if sbData, err := os.ReadFile("/etc/sing-box/sub.json"); err == nil {
				var sbSub struct {
					Token string `json:"token"`
				}
				if json.Unmarshal(sbData, &sbSub) == nil && sbSub.Token != "" {
					subToken = strings.TrimSpace(sbSub.Token)
				}
			}
			if subToken == "" {
				subToken = randomSecretPath()
			}
			_ = os.WriteFile(subTokenFile, []byte(subToken), 0600)
			_ = os.Chmod(subTokenFile, 0600)
		}
	}
	subToken = strings.Trim(subToken, "/")

	ageEncryptEnabled := getEnv("AGE_ENCRYPT_ENABLED", "false") == "true" || getEnv("AGE_ENCRYPT_ENABLED", "0") == "1"
	agePublicKey := getEnv("AGE_PUBLIC_KEY", "")
	if agePublicKey == "" {
		ageKeyFile := filepath.Join(dataDir, "age_public_key.txt")
		// #nosec G304 -- path is rooted in the operator-controlled data directory.
		if data, err := os.ReadFile(ageKeyFile); err == nil {
			agePublicKey = strings.TrimSpace(string(data))
		}
	}

	countriesRaw := getEnv("DISCOVERY_COUNTRIES", "")
	var countries []string
	if countriesRaw != "" {
		for _, c := range strings.Split(countriesRaw, ",") {
			c = strings.ToUpper(strings.TrimSpace(c))
			if len(c) == 2 {
				countries = append(countries, c)
			}
		}
	}

	proxyUser := getEnv("LOCAL_PROXY_USER", "", "PROXY_USER")
	proxyPass := getEnv("LOCAL_PROXY_PASS", "", "PROXY_PASS")
	proxyAuthFile := filepath.Join(dataDir, "proxy_auth.txt")
	if proxyUser == "" || proxyPass == "" {
		if data, err := os.ReadFile(proxyAuthFile); err == nil {
			parts := strings.Split(strings.TrimSpace(string(data)), ":")
			if len(parts) == 2 && parts[0] != "" && parts[1] != "" {
				if proxyUser == "" {
					proxyUser = parts[0]
				}
				if proxyPass == "" {
					proxyPass = parts[1]
				}
			}
		}
	}
	if proxyUser == "" {
		proxyUser = "vpn_" + randomAlphaNumeric(6)
	}
	if proxyPass == "" {
		proxyPass = randomAlphaNumeric(16)
	}
	_ = os.WriteFile(proxyAuthFile, []byte(proxyUser+":"+proxyPass), 0600)
	_ = os.Chmod(proxyAuthFile, 0600)

	cfg := &Config{
		ApiURL:    getEnv("VPNGATE_API_HTTPS_URL", "https://www.vpngate.net/api/iphone/"),
		MirrorURL: getEnv("VPNGATE_MIRROR_HTTPS_URL", "https://raw.githubusercontent.com/xiumuzidiao0/NXGate/data/mirror/vpngate.csv"),

		UIHost:            getEnv("UI_HOST", "0.0.0.0"),
		UIPort:            getEnvInt("UI_PORT", 8787, 1, 65535),
		UIPath:            uiPath,
		UIUsername:        uiUsername,
		UIPassword:        uiPassword,
		SubToken:          subToken,
		SubHost:           subHost,
		AgeEncryptEnabled: ageEncryptEnabled,
		AgePublicKey:      agePublicKey,

		ProxyHost:                 getEnv("LOCAL_PROXY_HOST", "127.0.0.1", "PROXY_HOST"),
		ProxyPort:                 getEnvInt("LOCAL_PROXY_PORT", 7928, 1, 65535, "PROXY_PORT"),
		ProxyUser:                 proxyUser,
		ProxyPass:                 proxyPass,
		ProxyGlobalMaxConnections: getEnvInt("LOCAL_PROXY_GLOBAL_MAX_CONNECTIONS", DefaultProxyGlobalMaxConnections, 1, MaxProxyGlobalMaxConnections),
		ProxyMaxConnections:       getEnvInt("LOCAL_PROXY_MAX_CONNECTIONS", 512, 16, 4096, "PROXY_MAX_CONNECTIONS"),

		FetchInterval: func() time.Duration {
			fetchSec := getEnvInt("FETCH_INTERVAL_SECONDS", 0, 60, 86400)
			if fetchSec == 0 {
				fetchMin := getEnvInt("FETCH_INTERVAL_MINUTES", 15, 1, 1440)
				fetchSec = fetchMin * 60
			}
			return time.Duration(fetchSec) * time.Second
		}(),
		CheckInterval:       time.Duration(getEnvInt("CHECK_INTERVAL_SECONDS", 20, 5, 300)) * time.Second,
		MaxScanRows:         getEnvInt("MAX_SCAN_ROWS", 1000, 10, 5000),
		NodeHotPoolSize:     getEnvLimit("NODE_HOT_POOL_SIZE", DefaultNodeHotPoolSize, MinNodeHotPoolSize, MaxNodeHotPoolSize),
		NodeStoreMaxSize:    getEnvLimit("NODE_STORE_MAX_SIZE", DefaultNodeStoreMaxSize, MinNodeStoreMaxSize, MaxNodeStoreMaxSize),
		NodeMinPerCountry:   getEnvInt("NODE_MIN_PER_COUNTRY", DefaultNodeMinPerCountry, 0, MaxNodeMinPerCountry),
		NodeMajorCountryCap: getEnvInt("NODE_MAJOR_COUNTRY_CAP", DefaultNodeMajorCountryCap, 0, MaxNodeMajorCountryCap),
		DiscoveryCountries:  countries,

		AutoRotateMinutes: getEnvInt("AUTO_ROTATE_INTERVAL_MINUTES", 0, 0, 1440),
		AutoRotateIPType:  getEnv("AUTO_ROTATE_IP_TYPE", "all"),

		TelegramBotToken: getEnv("TELEGRAM_BOT_TOKEN", ""),
		TelegramChatID:   getEnv("TELEGRAM_CHAT_ID", ""),

		OpenVPNCommand:  getEnv("OPENVPN_CMD", "openvpn", "OPENVPN_COMMAND"),
		OpenVPNAuthUser: getEnv("OPENVPN_AUTH_USER", "vpn"),
		OpenVPNAuthPass: getEnv("OPENVPN_AUTH_PASS", "vpn"),

		DataDir: dataDir,
	}
	if persisted != nil {
		cfg.applySettingsLocked(*persisted)
	}
	return cfg

}

func (c *Config) GetSettings() SettingsDTO {
	c.mu.RLock()
	defer c.mu.RUnlock()

	dto := c.settingsLocked()
	dto.UIPassword = "" // never expose the management password through GET/backup
	return dto
}

func (c *Config) settingsLocked() SettingsDTO {
	limit := c.ProxyGlobalMaxConnections
	if limit <= 0 {
		limit = DefaultProxyGlobalMaxConnections
	}
	hot := c.NodeHotPoolSize
	if hot == 0 {
		hot = DefaultNodeHotPoolSize
	}
	store := c.NodeStoreMaxSize
	if store == 0 {
		store = DefaultNodeStoreMaxSize
	}
	minCountry := c.NodeMinPerCountry
	majorCap := c.NodeMajorCountryCap
	return SettingsDTO{
		ProxyGlobalMaxConnections: &limit,
		UIPort:                    c.UIPort, UIPath: c.UIPath, UIUsername: c.UIUsername, UIPassword: c.UIPassword,
		SubToken: c.SubToken, SubHost: c.SubHost, AgeEncryptEnabled: c.AgeEncryptEnabled, AgePublicKey: c.AgePublicKey,
		ProxyPort: c.ProxyPort, ProxyUser: c.ProxyUser, ProxyPass: c.ProxyPass,
		NodeHotPoolSize:     &hot,
		NodeStoreMaxSize:    &store,
		NodeMinPerCountry:   &minCountry,
		NodeMajorCountryCap: &majorCap,
		AutoRotateMinutes:   c.AutoRotateMinutes, AutoRotateIPType: c.AutoRotateIPType,
		DiscoveryCountries: append([]string(nil), c.DiscoveryCountries...),
		TelegramBotToken:   c.TelegramBotToken, TelegramChatID: c.TelegramChatID,
	}
}

// GetNodeHotPoolSize returns the configured active hot pool limit (-1 means unlimited).
func (c *Config) GetNodeHotPoolSize() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.NodeHotPoolSize == 0 {
		return DefaultNodeHotPoolSize
	}
	return c.NodeHotPoolSize
}

// GetNodeStoreMaxSize returns the configured persistent node store limit (-1 means unlimited).
func (c *Config) GetNodeStoreMaxSize() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.NodeStoreMaxSize == 0 {
		return DefaultNodeStoreMaxSize
	}
	return c.NodeStoreMaxSize
}

// GetNodeMinPerCountry returns the minimum guaranteed active pool slots per country (0 = disabled).
func (c *Config) GetNodeMinPerCountry() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.NodeMinPerCountry
}

// GetNodeMajorCountryCap returns the per-country active pool cap for JP/KR/US (0 = disabled).
func (c *Config) GetNodeMajorCountryCap() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.NodeMajorCountryCap
}

func (c *Config) GetSubscriptionToken() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.SubToken != "" {
		return c.SubToken
	}
	if c.UIPath != "" {
		return c.UIPath
	}
	return ""
}

func (c *Config) GetProxyCredentials() (string, string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.ProxyUser, c.ProxyPass
}

// GetSubHost returns the optional custom domain/IP override for subscription URLs and node endpoints.
// An empty string means automatic detection.
func (c *Config) GetSubHost() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return strings.TrimSpace(c.SubHost)
}

// NormalizeSubHost validates and normalizes an optional custom subscription host (domain or IP).
// Empty input returns ("", nil) to represent automatic public IP detection.
func NormalizeSubHost(raw string) (string, error) {
	h := strings.TrimSpace(raw)
	if h == "" {
		return "", nil
	}
	if strings.ContainsAny(h, "\r\n\t /\\?#@'\",") {
		return "", fmt.Errorf("%w: sub_host 仅支持填写域名或 IP 地址（不含协议、端口或路径）", ErrInvalidSettings)
	}
	if strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]") {
		inner := h[1 : len(h)-1]
		if ip := net.ParseIP(inner); ip != nil {
			return ip.String(), nil
		}
		return "", fmt.Errorf("%w: sub_host IPv6 地址格式无效", ErrInvalidSettings)
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.String(), nil
	}
	if strings.Contains(h, ":") {
		return "", fmt.Errorf("%w: sub_host 仅支持填写域名或 IP 地址（请勿包含端口）", ErrInvalidSettings)
	}
	h = strings.TrimSuffix(h, ".")
	if h == "" || len(h) > 253 {
		return "", fmt.Errorf("%w: sub_host 域名长度无效", ErrInvalidSettings)
	}
	labels := strings.Split(h, ".")
	for _, lbl := range labels {
		if len(lbl) == 0 || len(lbl) > 63 || lbl[0] == '-' || lbl[len(lbl)-1] == '-' {
			return "", fmt.Errorf("%w: sub_host 域名格式无效", ErrInvalidSettings)
		}
		for i := 0; i < len(lbl); i++ {
			ch := lbl[i]
			isAlpha := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
			isDigit := ch >= '0' && ch <= '9'
			if !isAlpha && !isDigit && ch != '-' {
				return "", fmt.Errorf("%w: sub_host 包含非法字符", ErrInvalidSettings)
			}
		}
	}
	if len(labels) == 1 {
		allDigits := true
		for i := 0; i < len(labels[0]); i++ {
			if labels[0][i] < '0' || labels[0][i] > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			return "", fmt.Errorf("%w: sub_host 不能为纯数字", ErrInvalidSettings)
		}
	}
	return h, nil
}

func (c *Config) GetUICredentials() (string, string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.UIUsername, c.UIPassword
}

func (c *Config) VerifyUICredentials(user, pass string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()

	if c.UIUsername == "" && c.UIPassword == "" {
		return true
	}

	userMatch := subtle.ConstantTimeCompare([]byte(user), []byte(c.UIUsername)) == 1
	passMatch := subtle.ConstantTimeCompare([]byte(pass), []byte(c.UIPassword)) == 1
	return userMatch && passMatch
}

func (c *Config) IsUIAuthEnabled() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.UIUsername != "" || c.UIPassword != ""
}

func (c *Config) IsWildcardUIHost() bool {
	c.mu.RLock()
	host := strings.TrimSpace(c.UIHost)
	c.mu.RUnlock()
	return host == "" || host == "0.0.0.0" || host == "::" || host == "[::]"
}

func (c *Config) IsPublicUnauthenticated() bool {
	return !c.IsUIAuthEnabled() && c.IsWildcardUIHost()
}

func validateSettingsDTO(dto SettingsDTO) error {
	if dto.ProxyGlobalMaxConnections != nil && (*dto.ProxyGlobalMaxConnections < 1 || *dto.ProxyGlobalMaxConnections > MaxProxyGlobalMaxConnections) {
		return fmt.Errorf("%w: proxy_global_max_connections must be 1..%d", ErrInvalidSettings, MaxProxyGlobalMaxConnections)
	}
	if dto.NodeHotPoolSize != nil && *dto.NodeHotPoolSize != -1 && (*dto.NodeHotPoolSize < MinNodeHotPoolSize || *dto.NodeHotPoolSize > MaxNodeHotPoolSize) {
		return fmt.Errorf("%w: node_hot_pool_size must be -1 or %d..%d", ErrInvalidSettings, MinNodeHotPoolSize, MaxNodeHotPoolSize)
	}
	if dto.NodeStoreMaxSize != nil && *dto.NodeStoreMaxSize != -1 && (*dto.NodeStoreMaxSize < MinNodeStoreMaxSize || *dto.NodeStoreMaxSize > MaxNodeStoreMaxSize) {
		return fmt.Errorf("%w: node_store_max_size must be -1 or %d..%d", ErrInvalidSettings, MinNodeStoreMaxSize, MaxNodeStoreMaxSize)
	}
	if dto.NodeMinPerCountry != nil && (*dto.NodeMinPerCountry < 0 || *dto.NodeMinPerCountry > MaxNodeMinPerCountry) {
		return fmt.Errorf("%w: node_min_per_country must be 0..%d", ErrInvalidSettings, MaxNodeMinPerCountry)
	}
	if dto.NodeMajorCountryCap != nil && (*dto.NodeMajorCountryCap < 0 || *dto.NodeMajorCountryCap > MaxNodeMajorCountryCap) {
		return fmt.Errorf("%w: node_major_country_cap must be 0..%d", ErrInvalidSettings, MaxNodeMajorCountryCap)
	}
	for name, value := range map[string]string{
		"ui_path":             dto.UIPath,
		"ui_username":         dto.UIUsername,
		"ui_password":         dto.UIPassword,
		"sub_token":           dto.SubToken,
		"sub_host":            dto.SubHost,
		"proxy_user":          dto.ProxyUser,
		"proxy_pass":          dto.ProxyPass,
		"telegram_bot_token":  dto.TelegramBotToken,
		"telegram_chat_id":    dto.TelegramChatID,
		"age_public_key":      dto.AgePublicKey,
		"auto_rotate_ip_type": dto.AutoRotateIPType,
	} {
		if strings.ContainsAny(value, "\r\n") {
			return fmt.Errorf("%w: %s 不能包含换行符", ErrInvalidSettings, name)
		}
	}
	for _, country := range dto.DiscoveryCountries {
		if strings.ContainsAny(country, "\r\n") {
			return fmt.Errorf("%w: discovery_countries 不能包含换行符", ErrInvalidSettings)
		}
	}
	if _, err := NormalizeSubHost(dto.SubHost); err != nil {
		return err
	}
	return nil
}

func (c *Config) UpdateSettings(dto SettingsDTO) error {
	return c.UpdateSettingsWithPresence(dto, nil, nil)
}

func (c *Config) UpdateSettingsWithPresence(dto SettingsDTO, present map[string]bool, disableUIAuth *bool) error {
	if err := validateSettingsDTO(dto); err != nil {
		return err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	pending := &Config{}
	pending.applySettingsLocked(c.settingsLocked())
	pending.applySettingsLocked(dto)

	if present != nil && present["ui_path"] {
		pending.UIPath = strings.Trim(strings.TrimSpace(dto.UIPath), "/")
	}
	if present != nil && present["sub_host"] {
		if norm, err := NormalizeSubHost(dto.SubHost); err == nil {
			pending.SubHost = norm
		}
	}
	if disableUIAuth != nil && *disableUIAuth {
		pending.UIUsername = ""
		pending.UIPassword = ""
	} else {
		nextUser := pending.UIUsername
		nextPass := pending.UIPassword
		if present != nil && present["ui_username"] {
			nextUser = strings.TrimSpace(dto.UIUsername)
		}
		if present != nil && present["ui_password"] {
			nextPass = strings.TrimSpace(dto.UIPassword)
		}
		if (nextUser == "") != (nextPass == "") {
			return fmt.Errorf("%w: 管理员账号和密码必须同时填写，或启用免鉴权模式", ErrInvalidSettings)
		}
		pending.UIUsername = nextUser
		pending.UIPassword = nextPass
	}

	data, err := json.MarshalIndent(pending.settingsLocked(), "", "  ")
	if err == nil {
		err = atomicSettingsWrite(filepath.Join(c.DataDir, "settings.json"), data)
	}
	if err != nil {
		return fmt.Errorf("persist settings: %w", err)
	}
	c.applySettingsLocked(pending.settingsLocked())
	c.UIPath = pending.UIPath
	c.SubHost = pending.SubHost
	c.UIUsername = pending.UIUsername
	c.UIPassword = pending.UIPassword
	if c.UIPath == "" {
		_ = os.Remove(filepath.Join(c.DataDir, "admin_path.txt"))
	}
	if c.UIUsername == "" && c.UIPassword == "" {
		_ = os.Remove(filepath.Join(c.DataDir, "ui_password.txt"))
	}
	return nil
}

func (c *Config) applySettingsLocked(dto SettingsDTO) {
	if dto.ProxyGlobalMaxConnections != nil {
		if *dto.ProxyGlobalMaxConnections < 1 || *dto.ProxyGlobalMaxConnections > MaxProxyGlobalMaxConnections {
			panic("invalid persisted proxy global budget")
		}
		c.ProxyGlobalMaxConnections = *dto.ProxyGlobalMaxConnections
	}
	if dto.UIPort > 0 && dto.UIPort < 65536 {
		c.UIPort = dto.UIPort
	}
	if dto.ProxyPort > 0 && dto.ProxyPort < 65536 {
		c.ProxyPort = dto.ProxyPort
	}
	if strings.TrimSpace(dto.UIPath) != "" {
		c.UIPath = strings.Trim(strings.TrimSpace(dto.UIPath), "/")
	}
	if strings.TrimSpace(dto.SubToken) != "" {
		c.SubToken = strings.Trim(strings.TrimSpace(dto.SubToken), "/")
	}
	if strings.TrimSpace(dto.SubHost) != "" {
		if norm, err := NormalizeSubHost(dto.SubHost); err == nil {
			c.SubHost = norm
		}
	}
	if strings.TrimSpace(dto.UIUsername) != "" {
		c.UIUsername = strings.TrimSpace(dto.UIUsername)
	}
	if strings.TrimSpace(dto.UIPassword) != "" {
		c.UIPassword = strings.TrimSpace(dto.UIPassword)
	}
	if dto.ProxyUser != "" {
		c.ProxyUser = strings.TrimSpace(dto.ProxyUser)
	}
	if dto.ProxyPass != "" {
		c.ProxyPass = strings.TrimSpace(dto.ProxyPass)
	}
	if dto.NodeHotPoolSize != nil {
		v := *dto.NodeHotPoolSize
		if v == 0 {
			v = DefaultNodeHotPoolSize
		}
		c.NodeHotPoolSize = v
	}
	if dto.NodeStoreMaxSize != nil {
		v := *dto.NodeStoreMaxSize
		if v == 0 {
			v = DefaultNodeStoreMaxSize
		}
		c.NodeStoreMaxSize = v
	}
	if dto.NodeMinPerCountry != nil {
		c.NodeMinPerCountry = *dto.NodeMinPerCountry
	}
	if dto.NodeMajorCountryCap != nil {
		c.NodeMajorCountryCap = *dto.NodeMajorCountryCap
	}
	if dto.AutoRotateMinutes >= 0 {
		c.AutoRotateMinutes = dto.AutoRotateMinutes
	}
	if dto.AutoRotateIPType != "" {
		c.AutoRotateIPType = dto.AutoRotateIPType
	}
	if dto.DiscoveryCountries != nil {
		c.DiscoveryCountries = dto.DiscoveryCountries
	}
	c.TelegramBotToken = strings.TrimSpace(dto.TelegramBotToken)
	c.TelegramChatID = strings.TrimSpace(dto.TelegramChatID)
	c.AgeEncryptEnabled = dto.AgeEncryptEnabled
	c.AgePublicKey = strings.TrimSpace(dto.AgePublicKey)
}

// Atomic rename avoids truncated credentials on interruption. Never fall back to defaults on read errors.
func atomicSettingsWrite(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func initialUIPassword(dataDir string) string {
	if pass := getEnv("UI_PASSWORD", ""); pass != "" {
		return pass
	}
	path := filepath.Join(dataDir, "ui_password.txt")
	if data, err := os.ReadFile(path); err == nil {
		if pass := strings.TrimSpace(string(data)); pass != "" {
			return pass
		}
		panic("empty persisted UI password")
	} else if !os.IsNotExist(err) {
		panic(fmt.Errorf("read UI password: %w", err))
	}
	secret := make([]byte, 24)
	if _, err := rand.Read(secret); err != nil {
		panic(fmt.Errorf("generate UI password: %w", err))
	}
	pass := hex.EncodeToString(secret)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if os.IsExist(err) {
		return initialUIPassword(dataDir)
	}
	if err != nil {
		panic(fmt.Errorf("save UI password: %w", err))
	}
	_, err = f.WriteString(pass)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		panic(err)
	}
	if closeErr != nil {
		panic(closeErr)
	}
	return pass
}
