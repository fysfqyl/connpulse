package server

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"math"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"connpulse/internal/auth"
	"connpulse/internal/collector"
	"connpulse/internal/config"
	"connpulse/internal/geo"
	"connpulse/internal/mask"
)

// ServerInfo 描述地图飞线终点的服务器节点位置
type ServerInfo struct {
	Name     string  `json:"name"`
	Location string  `json:"location,omitempty"`
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
	Ready    bool    `json:"ready"`
}

// PublicItem 公开视角连接项（绝不包含完整 IP 与敏感元数据；坐标四舍五入到 0.1° 仅用于地图飞线）
type PublicItem struct {
	Protocol   string  `json:"protocol"`
	Family     string  `json:"family"`
	IP         string  `json:"ip"` // 脱敏后的 IP
	Location   string  `json:"location"`
	Country    string  `json:"country,omitempty"`
	City       string  `json:"city,omitempty"`
	Lat        float64 `json:"lat,omitempty"`
	Lon        float64 `json:"lon,omitempty"`
	State      string  `json:"state"`
	RemotePort int     `json:"remote_port,omitempty"`
	LocalPort  int     `json:"local_port,omitempty"`
}

// AdminItem 管理员视角连接项（包含完整 IP 与高精度归属地详情）
type AdminItem struct {
	Protocol   string  `json:"protocol"`
	Family     string  `json:"family"`
	IP         string  `json:"ip"` // 完整原始 IP
	LocalIP    string  `json:"local_ip,omitempty"`
	Location   string  `json:"location"`
	Country    string  `json:"country,omitempty"`
	Region     string  `json:"region,omitempty"`
	City       string  `json:"city,omitempty"`
	District   string  `json:"district,omitempty"`
	ISP        string  `json:"isp,omitempty"`
	ASN        string  `json:"asn,omitempty"`
	Lat        float64 `json:"lat,omitempty"`
	Lon        float64 `json:"lon,omitempty"`
	Proxy      bool    `json:"proxy,omitempty"`
	Hosting    bool    `json:"hosting,omitempty"`
	Mobile     bool    `json:"mobile,omitempty"`
	GeoSource  string  `json:"geo_source,omitempty"`
	State      string  `json:"state"`
	RemotePort int     `json:"remote_port,omitempty"`
	LocalPort  int     `json:"local_port,omitempty"`
	Source     string  `json:"source"`
}

// SnapshotPayload 返回给前端的实时快照结构
type SnapshotPayload struct {
	Timestamp string         `json:"timestamp"`
	IsAdmin   bool           `json:"is_admin"`
	Total     int            `json:"total"`
	Protocols map[string]int `json:"protocols"`
	Sources   []string       `json:"sources"`
	GeoOnline bool           `json:"geo_online"`
	HasXDB    bool           `json:"has_xdb"`
	Demo      bool           `json:"demo"`
	Server    ServerInfo     `json:"server"`
	Items     any            `json:"items"`
	Error     string         `json:"error,omitempty"`
}

type subscriber struct {
	ch      chan []byte
	isAdmin bool
}

// Server 负责采集调度、脱敏隔离与 HTTP/SSE 服务
type Server struct {
	cfg       *config.Config
	auth      *auth.Manager
	collector *collector.Collector
	resolver  *geo.Resolver
	webFS     fs.FS

	mu           sync.RWMutex
	publicJSON   []byte
	adminJSON    []byte
	lastConns    []collector.Connection
	lastSources  []string
	lastErr      string
	serverInfo   ServerInfo
	subs         map[*subscriber]struct{}
	refreshCh    chan struct{}
	stopCh       chan struct{}
	refreshTimer *time.Ticker
}

// New 创建服务实例
func New(cfg *config.Config, authMgr *auth.Manager, col *collector.Collector, webFS fs.FS) (*Server, string) {
	s := &Server{
		cfg:       cfg,
		auth:      authMgr,
		collector: col,
		webFS:     webFS,
		subs:      make(map[*subscriber]struct{}),
		refreshCh: make(chan struct{}, 1),
		stopCh:    make(chan struct{}),
	}

	resolver, geoStatus := geo.NewResolver(geo.Options{
		XDBPath:      cfg.XDBPath,
		Online:       cfg.GeoOnline,
		OnlineSource: cfg.GeoOnlineSource,
		IPInfoToken:  cfg.IPInfoToken,
		Lang:         cfg.GeoLang,
		CacheTTL:     cfg.GeoCacheTTL,
		OnlineQPM:    cfg.GeoOnlineQPM,
		OnUpdate: func() {
			s.triggerBroadcast()
		},
	})
	s.resolver = resolver

	// 初始化飞线终点（服务器所在地）
	if cfg.HasServerCoord {
		s.serverInfo = ServerInfo{
			Name:  cfg.ServerName,
			Lat:   cfg.ServerLat,
			Lon:   cfg.ServerLon,
			Ready: true,
		}
	} else if cfg.Demo {
		s.serverInfo = ServerInfo{
			Name:     cfg.ServerName,
			Location: "中国 · 上海",
			Lat:      31.23,
			Lon:      121.47,
			Ready:    true,
		}
	} else {
		s.serverInfo = ServerInfo{Name: cfg.ServerName}
		if cfg.GeoOnline {
			go func() {
				if info, err := resolver.DetectSelfLocation(); err == nil && (info.Lat != 0 || info.Lon != 0) {
					s.mu.Lock()
					s.serverInfo = ServerInfo{
						Name:     cfg.ServerName,
						Location: info.Label,
						Lat:      math.Round(info.Lat*10) / 10,
						Lon:      math.Round(info.Lon*10) / 10,
						Ready:    true,
					}
					s.mu.Unlock()
					log.Printf("已自动识别服务器位置: %s (%.1f, %.1f)", info.Label, info.Lat, info.Lon)
					s.triggerBroadcast()
				}
			}()
		}
	}

	// 启动前先采样一次
	s.collectAndBroadcast()
	return s, geoStatus
}

// StartLoops 启动后台定时采样与会话清理协程
func (s *Server) StartLoops() {
	s.refreshTimer = time.NewTicker(s.cfg.RefreshInterval)
	go func() {
		cleanupTicker := time.NewTicker(5 * time.Minute)
		defer cleanupTicker.Stop()
		for {
			select {
			case <-s.stopCh:
				s.refreshTimer.Stop()
				return
			case <-s.refreshTimer.C:
				s.collectAndBroadcast()
			case <-s.refreshCh:
				s.broadcastCurrent()
			case <-cleanupTicker.C:
				s.auth.Cleanup()
			}
		}
	}()
}

// Close 优雅释放资源
func (s *Server) Close() {
	select {
	case <-s.stopCh:
	default:
		close(s.stopCh)
	}
	s.resolver.Close()
}

func (s *Server) triggerBroadcast() {
	select {
	case s.refreshCh <- struct{}{}:
	default:
	}
}

func (s *Server) collectAndBroadcast() {
	conns, sources, err := s.collector.Snapshot()
	errMsg := ""
	if err != nil {
		errMsg = err.Error()
		log.Printf("[采集警告] %v", err)
	}

	s.mu.Lock()
	s.lastConns = conns
	s.lastSources = sources
	s.lastErr = errMsg
	s.mu.Unlock()

	s.broadcastCurrent()
}

func (s *Server) broadcastCurrent() {
	s.mu.RLock()
	conns := s.lastConns
	sources := s.lastSources
	errMsg := s.lastErr
	srvInfo := s.serverInfo
	s.mu.RUnlock()

	now := time.Now().Format(time.RFC3339)
	protoCounts := make(map[string]int)
	pubItems := make([]PublicItem, 0, len(conns))
	admItems := make([]AdminItem, 0, len(conns))

	for _, c := range conns {
		protoCounts[c.Protocol]++
		g := s.resolver.Lookup(c.RemoteIP)

		pubItems = append(pubItems, PublicItem{
			Protocol:   c.Protocol,
			Family:     c.Family,
			IP:         mask.MaskIP(c.RemoteIP, s.cfg.MaskIPv4Keep, s.cfg.MaskIPv6Keep),
			Location:   g.Label,
			Country:    g.Country,
			City:       g.City,
			Lat:        math.Round(g.Lat*10) / 10,
			Lon:        math.Round(g.Lon*10) / 10,
			State:      c.State,
			RemotePort: c.RemotePort,
			LocalPort:  c.LocalPort,
		})

		admItems = append(admItems, AdminItem{
			Protocol:   c.Protocol,
			Family:     c.Family,
			IP:         c.RemoteIP,
			LocalIP:    c.LocalIP,
			Location:   g.Label,
			Country:    g.Country,
			Region:     g.Region,
			City:       g.City,
			District:   g.District,
			ISP:        g.ISP,
			ASN:        g.ASN,
			Lat:        g.Lat,
			Lon:        g.Lon,
			Proxy:      g.Proxy,
			Hosting:    g.Hosting,
			Mobile:     g.Mobile,
			GeoSource:  g.Source,
			State:      c.State,
			RemotePort: c.RemotePort,
			LocalPort:  c.LocalPort,
			Source:     c.Source,
		})
	}

	pubPayload := SnapshotPayload{
		Timestamp: now,
		IsAdmin:   false,
		Total:     len(pubItems),
		Protocols: protoCounts,
		Sources:   sources,
		GeoOnline: s.cfg.GeoOnline,
		HasXDB:    s.resolver.HasXDB(),
		Demo:      s.cfg.Demo,
		Server:    srvInfo,
		Items:     pubItems,
		Error:     errMsg,
	}
	admPayload := SnapshotPayload{
		Timestamp: now,
		IsAdmin:   true,
		Total:     len(admItems),
		Protocols: protoCounts,
		Sources:   sources,
		GeoOnline: s.cfg.GeoOnline,
		HasXDB:    s.resolver.HasXDB(),
		Demo:      s.cfg.Demo,
		Server:    srvInfo,
		Items:     admItems,
		Error:     errMsg,
	}

	pubBytes, _ := json.Marshal(pubPayload)
	admBytes, _ := json.Marshal(admPayload)

	s.mu.Lock()
	s.publicJSON = pubBytes
	s.adminJSON = admBytes
	for sub := range s.subs {
		data := pubBytes
		if sub.isAdmin {
			data = admBytes
		}
		select {
		case sub.ch <- data:
		default:
			// 客户端消费过慢时丢弃旧帧，保证实时性
		}
	}
	s.mu.Unlock()
}

// Handler 返回注册好全部路由的 HTTP Handler
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	mux.HandleFunc("GET /api/connections", s.handleConnections)
	mux.HandleFunc("GET /api/stream", s.handleStream)
	mux.HandleFunc("GET /api/auth/me", s.handleMe)
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)

	fileServer := http.FileServer(http.FS(s.webFS))
	mux.Handle("/", fileServer)

	return securityHeaders(mux)
}

func (s *Server) handleConnections(w http.ResponseWriter, r *http.Request) {
	isAdmin := s.auth.IsAdmin(r)
	s.mu.RLock()
	data := s.publicJSON
	if isAdmin {
		data = s.adminJSON
	}
	s.mu.RUnlock()

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "不支持流式推送", http.StatusInternalServerError)
		return
	}

	isAdmin := s.auth.IsAdmin(r)
	sub := &subscriber{
		ch:      make(chan []byte, 4),
		isAdmin: isAdmin,
	}

	s.mu.Lock()
	s.subs[sub] = struct{}{}
	initial := s.publicJSON
	if isAdmin {
		initial = s.adminJSON
	}
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		delete(s.subs, sub)
		s.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no") // 防止 Nginx 缓冲 SSE

	// 立即下发第一帧
	if len(initial) > 0 {
		fmt.Fprintf(w, "data: %s\n\n", initial)
		flusher.Flush()
	}

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.stopCh:
			return
		case msg := <-sub.ch:
			fmt.Fprintf(w, "data: %s\n\n", msg)
			flusher.Flush()
		case <-heartbeat.C:
			fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"is_admin": s.auth.IsAdmin(r),
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	clientIP := s.clientIP(r)
	if !s.auth.AllowAttempt(clientIP) {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error": "尝试次数过多，请 5 分钟后再试",
		})
		return
	}

	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}

	if !s.auth.VerifyCredentials(req.Username, req.Password) {
		s.auth.RecordFailure(clientIP)
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "用户名或密码错误"})
		return
	}

	s.auth.ClearFailures(clientIP)
	if err := s.auth.CreateSession(w, req.Username); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "创建会话失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "is_admin": true})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.auth.DestroySession(w, r)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "is_admin": false})
}

func (s *Server) clientIP(r *http.Request) string {
	if s.cfg.TrustProxy {
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			if idx := strings.Index(xff, ","); idx > 0 {
				return strings.TrimSpace(xff[:idx])
			}
			return xff
		}
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			return xri
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}
