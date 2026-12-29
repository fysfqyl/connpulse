package config

import (
	"crypto/rand"
	"encoding/base64"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config 保存服务运行所需的全部配置
type Config struct {
	ListenAddr       string
	RefreshInterval  time.Duration
	AdminUser        string
	AdminPass        string
	GeneratedPass    bool
	SessionTTL       time.Duration
	CookieSecure     bool
	TrustProxy       bool
	MaskIPv4Keep     int
	MaskIPv6Keep     int
	IncludeLoopback  bool
	IncludePrivate   bool
	ExcludePorts     map[int]bool
	IncludeProtocols map[string]bool
	XDBPath          string
	GeoOnline        bool
	GeoOnlineSource  string // auto, ip-api, ipinfo
	IPInfoToken      string
	GeoLang          string
	GeoCacheTTL      time.Duration
	GeoOnlineQPM     int // 在线查询每分钟最大请求数
	ServerName       string
	ServerLat        float64
	ServerLon        float64
	HasServerCoord   bool
	Demo             bool
}

// Load 从环境变量和命令行参数加载配置（命令行优先）
func Load() (*Config, error) {
	cfg := &Config{
		ExcludePorts:     make(map[int]bool),
		IncludeProtocols: make(map[string]bool),
	}

	var (
		refreshStr   string
		sessionStr   string
		cacheTTLStr  string
		excludePorts string
		includeProto string
	)

	flag.StringVar(&cfg.ListenAddr, "listen", getEnv("CONNPULSE_LISTEN", ":8080"), "HTTP 监听地址")
	flag.StringVar(&refreshStr, "interval", getEnv("CONNPULSE_INTERVAL", "1s"), "连接采样间隔，例如 1s、2s")
	flag.StringVar(&cfg.AdminUser, "admin-user", getEnv("CONNPULSE_ADMIN_USER", "admin"), "管理员用户名")
	flag.StringVar(&cfg.AdminPass, "admin-pass", getEnv("CONNPULSE_ADMIN_PASS", ""), "管理员密码（留空则启动时随机生成）")
	flag.StringVar(&sessionStr, "session-ttl", getEnv("CONNPULSE_SESSION_TTL", "12h"), "管理员登录态有效期")
	flag.BoolVar(&cfg.CookieSecure, "cookie-secure", getEnvBool("CONNPULSE_COOKIE_SECURE", false), "是否为 Cookie 设置 Secure（HTTPS 下建议开启）")
	flag.BoolVar(&cfg.TrustProxy, "trust-proxy", getEnvBool("CONNPULSE_TRUST_PROXY", false), "是否信任反向代理头（用于登录限流识别客户端 IP）")
	flag.IntVar(&cfg.MaskIPv4Keep, "mask-v4", getEnvInt("CONNPULSE_MASK_V4", 2), "IPv4 脱敏保留段数 (1~3)")
	flag.IntVar(&cfg.MaskIPv6Keep, "mask-v6", getEnvInt("CONNPULSE_MASK_V6", 2), "IPv6 脱敏保留组数 (1~4)")
	flag.BoolVar(&cfg.IncludeLoopback, "include-loopback", getEnvBool("CONNPULSE_INCLUDE_LOOPBACK", false), "是否显示回环地址连接 (127.0.0.1 / ::1)")
	flag.BoolVar(&cfg.IncludePrivate, "include-private", getEnvBool("CONNPULSE_INCLUDE_PRIVATE", false), "是否显示内网地址连接（含 RFC1918 与 CGNAT 100.64.0.0/10）")
	flag.StringVar(&excludePorts, "exclude-ports", getEnv("CONNPULSE_EXCLUDE_PORTS", ""), "排除的本地端口列表（逗号分隔，如 8080,22）")
	flag.StringVar(&includeProto, "protocols", getEnv("CONNPULSE_PROTOCOLS", ""), "仅显示指定协议（逗号分隔，如 TCP,UDP,ICMP；留空表示全部）")
	flag.StringVar(&cfg.XDBPath, "xdb", getEnv("CONNPULSE_XDB_PATH", "ip2region.xdb"), "ip2region v2 离线库路径")
	flag.BoolVar(&cfg.GeoOnline, "geo-online", getEnvBool("CONNPULSE_GEO_ONLINE", true), "是否启用高精度在线 IP 归属地补全")
	flag.StringVar(&cfg.GeoOnlineSource, "geo-source", getEnv("CONNPULSE_GEO_SOURCE", "auto"), "在线归属地源: auto | ip-api | ipinfo")
	flag.StringVar(&cfg.IPInfoToken, "ipinfo-token", getEnv("CONNPULSE_IPINFO_TOKEN", ""), "ipinfo.io API Token（可选，提高精度与配额）")
	flag.StringVar(&cfg.GeoLang, "geo-lang", getEnv("CONNPULSE_GEO_LANG", "zh-CN"), "在线归属地返回语言")
	flag.StringVar(&cacheTTLStr, "geo-cache-ttl", getEnv("CONNPULSE_GEO_CACHE_TTL", "24h"), "IP 归属地缓存有效期")
	flag.IntVar(&cfg.GeoOnlineQPM, "geo-qpm", getEnvInt("CONNPULSE_GEO_QPM", 40), "在线归属地查询每分钟最大请求数")
	flag.StringVar(&cfg.ServerName, "server-name", getEnv("CONNPULSE_SERVER_NAME", "本机服务器"), "服务器节点显示名称（用于地图飞线终点）")
	serverLatStr := flag.String("server-lat", getEnv("CONNPULSE_SERVER_LAT", ""), "服务器所在地纬度（留空则自动探测）")
	serverLonStr := flag.String("server-lon", getEnv("CONNPULSE_SERVER_LON", ""), "服务器所在地经度（留空则自动探测）")
	flag.BoolVar(&cfg.Demo, "demo", getEnvBool("CONNPULSE_DEMO", false), "启用演示模式（生成模拟全协议连接数据）")

	flag.Parse()

	if strings.TrimSpace(*serverLatStr) != "" && strings.TrimSpace(*serverLonStr) != "" {
		lat, err1 := strconv.ParseFloat(strings.TrimSpace(*serverLatStr), 64)
		lon, err2 := strconv.ParseFloat(strings.TrimSpace(*serverLonStr), 64)
		if err1 == nil && err2 == nil && lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180 {
			cfg.ServerLat = lat
			cfg.ServerLon = lon
			cfg.HasServerCoord = true
		}
	}

	var err error
	cfg.RefreshInterval, err = time.ParseDuration(refreshStr)
	if err != nil || cfg.RefreshInterval < 300*time.Millisecond {
		return nil, fmt.Errorf("无效的采样间隔 %q（最小 300ms）", refreshStr)
	}

	cfg.SessionTTL, err = time.ParseDuration(sessionStr)
	if err != nil || cfg.SessionTTL < time.Minute {
		return nil, fmt.Errorf("无效的 session-ttl %q", sessionStr)
	}

	cfg.GeoCacheTTL, err = time.ParseDuration(cacheTTLStr)
	if err != nil || cfg.GeoCacheTTL < time.Minute {
		return nil, fmt.Errorf("无效的 geo-cache-ttl %q", cacheTTLStr)
	}

	if cfg.MaskIPv4Keep < 1 || cfg.MaskIPv4Keep > 3 {
		cfg.MaskIPv4Keep = 2
	}
	if cfg.MaskIPv6Keep < 1 || cfg.MaskIPv6Keep > 4 {
		cfg.MaskIPv6Keep = 2
	}
	if cfg.GeoOnlineQPM < 1 {
		cfg.GeoOnlineQPM = 1
	}

	cfg.ExcludePorts = parsePortSet(excludePorts)
	cfg.IncludeProtocols = parseUpperSet(includeProto)

	if cfg.AdminPass == "" {
		cfg.AdminPass = generatePassword(18)
		cfg.GeneratedPass = true
	}

	return cfg, nil
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getEnvBool(key string, fallback bool) bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv(key)))
	if v == "" {
		return fallback
	}
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func getEnvInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func parsePortSet(raw string) map[int]bool {
	res := make(map[int]bool)
	for _, part := range strings.Split(raw, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		if n, err := strconv.Atoi(p); err == nil && n > 0 && n <= 65535 {
			res[n] = true
		}
	}
	return res
}

func parseUpperSet(raw string) map[string]bool {
	res := make(map[string]bool)
	for _, part := range strings.Split(raw, ",") {
		p := strings.TrimSpace(strings.ToUpper(part))
		if p != "" {
			res[p] = true
		}
	}
	return res
}

func generatePassword(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		// 极少发生的降级情况
		return fmt.Sprintf("cp-%d", time.Now().UnixNano())
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
