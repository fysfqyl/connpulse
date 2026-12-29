package geo

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"connpulse/internal/mask"
)

// Info 表示解析后的高精度 IP 归属地详情
type Info struct {
	Country  string  `json:"country,omitempty"`
	Region   string  `json:"region,omitempty"`
	City     string  `json:"city,omitempty"`
	District string  `json:"district,omitempty"`
	ISP      string  `json:"isp,omitempty"`
	ASN      string  `json:"asn,omitempty"`
	Lat      float64 `json:"lat,omitempty"`
	Lon      float64 `json:"lon,omitempty"`
	Proxy    bool    `json:"proxy,omitempty"`
	Hosting  bool    `json:"hosting,omitempty"`
	Mobile   bool    `json:"mobile,omitempty"`
	Label    string  `json:"label"`            // 面向展示的简洁归属地文本
	Source   string  `json:"source,omitempty"` // special | xdb | ip-api | ipinfo | pending | unknown
}

type cacheEntry struct {
	info      Info
	expiresAt time.Time
	enriched  bool // 是否已完成在线高精度补全
}

// Resolver 多源高精度 IP 归属地解析器
// 优先级：内网/特殊地址 -> 内存缓存 -> 离线 ip2region.xdb -> 异步在线高精度补全
type Resolver struct {
	xdb          *XDBSearcher
	online       bool
	onlineSource string // auto | ip-api | ipinfo
	ipinfoToken  string
	lang         string
	cacheTTL     time.Duration
	client       *http.Client

	mu       sync.RWMutex
	cache    map[string]cacheEntry
	inflight map[string]bool

	queue    chan string
	stopCh   chan struct{}
	minGap   time.Duration
	onUpdate func() // 异步补全完成后通知上层推送刷新
}

// Options 解析器配置
type Options struct {
	XDBPath      string
	Online       bool
	OnlineSource string
	IPInfoToken  string
	Lang         string
	CacheTTL     time.Duration
	OnlineQPM    int
	OnUpdate     func()
}

// NewResolver 创建归属地解析器；若离线 xdb 不存在则优雅降级不报错
func NewResolver(opts Options) (*Resolver, string) {
	if opts.CacheTTL <= 0 {
		opts.CacheTTL = 24 * time.Hour
	}
	if opts.OnlineQPM <= 0 {
		opts.OnlineQPM = 40
	}
	if opts.Lang == "" {
		opts.Lang = "zh-CN"
	}

	r := &Resolver{
		online:       opts.Online,
		onlineSource: strings.ToLower(strings.TrimSpace(opts.OnlineSource)),
		ipinfoToken:  strings.TrimSpace(opts.IPInfoToken),
		lang:         opts.Lang,
		cacheTTL:     opts.CacheTTL,
		client:       &http.Client{Timeout: 5 * time.Second},
		cache:        make(map[string]cacheEntry),
		inflight:     make(map[string]bool),
		queue:        make(chan string, 512),
		stopCh:       make(chan struct{}),
		minGap:       time.Minute / time.Duration(opts.OnlineQPM),
		onUpdate:     opts.OnUpdate,
	}

	// 内置演示/常见公共 DNS 坐标，确保离线或演示模式下地图飞线立即可用
	r.seedDemoCoords()

	status := "未加载离线 xdb"
	if opts.XDBPath != "" {
		if searcher, err := LoadXDB(opts.XDBPath); err == nil {
			r.xdb = searcher
			status = fmt.Sprintf("已加载离线库 %s", opts.XDBPath)
		} else {
			status = fmt.Sprintf("未找到/无法加载离线库 %s（将使用在线高精度补全）", opts.XDBPath)
		}
	}

	if r.online {
		go r.worker()
	}
	return r, status
}

// Close 停止后台异步查询协程
func (r *Resolver) Close() {
	select {
	case <-r.stopCh:
	default:
		close(r.stopCh)
	}
}

// HasXDB 是否成功加载离线 ip2region.xdb
func (r *Resolver) HasXDB() bool {
	return r.xdb != nil
}

// DetectSelfLocation 探测当前服务器公网出口所在地（用于地图飞线终点）
func (r *Resolver) DetectSelfLocation() (Info, error) {
	u := fmt.Sprintf("http://ip-api.com/json/?lang=%s&fields=status,country,regionName,city,isp,as,lat,lon",
		url.QueryEscape(r.lang))
	resp, err := r.client.Get(u)
	if err != nil {
		return Info{}, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
	if err != nil {
		return Info{}, err
	}
	var res struct {
		Status     string  `json:"status"`
		Country    string  `json:"country"`
		RegionName string  `json:"regionName"`
		City       string  `json:"city"`
		ISP        string  `json:"isp"`
		AS         string  `json:"as"`
		Lat        float64 `json:"lat"`
		Lon        float64 `json:"lon"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return Info{}, err
	}
	if res.Status != "success" {
		return Info{}, fmt.Errorf("self geo status=%s", res.Status)
	}
	info := Info{
		Country: res.Country,
		Region:  res.RegionName,
		City:    res.City,
		ISP:     res.ISP,
		ASN:     res.AS,
		Lat:     res.Lat,
		Lon:     res.Lon,
		Source:  "self",
	}
	info.Label = formatLabel(info)
	return info, nil
}

func (r *Resolver) seedDemoCoords() {
	farFuture := time.Now().Add(365 * 24 * time.Hour)
	seeds := map[string]Info{
		"112.96.173.45":           {Country: "中国", Region: "广东", City: "广州", ISP: "中国联通", Lat: 23.13, Lon: 113.26, Source: "seed"},
		"180.101.50.242":          {Country: "中国", Region: "江苏", City: "南京", ISP: "中国电信", Lat: 32.06, Lon: 118.80, Source: "seed"},
		"39.156.66.10":            {Country: "中国", Region: "北京", City: "北京", ISP: "中国移动", Lat: 39.90, Lon: 116.41, Source: "seed"},
		"123.125.114.144":         {Country: "中国", Region: "北京", City: "海淀", ISP: "中国联通", Lat: 39.96, Lon: 116.30, Source: "seed"},
		"101.226.103.106":         {Country: "中国", Region: "上海", City: "上海", ISP: "中国电信", Lat: 31.23, Lon: 121.47, Source: "seed"},
		"2409:8a55:1234:5678::1a": {Country: "中国", Region: "浙江", City: "杭州", ISP: "中国移动", Lat: 30.27, Lon: 120.15, Source: "seed"},
		"2001:4860:4860::8888":    {Country: "美国", Region: "加利福尼亚", City: "山景城", ISP: "Google", ASN: "AS15169", Lat: 37.39, Lon: -122.08, Source: "seed"},
		"8.8.8.8":                 {Country: "美国", Region: "加利福尼亚", City: "山景城", ISP: "Google DNS", ASN: "AS15169", Lat: 37.41, Lon: -122.08, Source: "seed"},
		"1.1.1.1":                 {Country: "澳大利亚", Region: "新南威尔士", City: "悉尼", ISP: "Cloudflare", ASN: "AS13335", Lat: -33.87, Lon: 151.21, Source: "seed"},
		"198.51.100.24":           {Country: "德国", Region: "黑森州", City: "法兰克福", ISP: "Example ISP", Lat: 50.11, Lon: 8.68, Source: "seed"},
	}
	for ip, info := range seeds {
		info.Label = formatLabel(info)
		r.cache[ip] = cacheEntry{
			info:      info,
			expiresAt: farFuture,
			enriched:  true,
		}
	}
}

// Lookup 非阻塞查询归属地；如需更精细的在线结果会异步入队补全
func (r *Resolver) Lookup(ip string) Info {
	if label, ok := mask.SpecialLabel(ip); ok {
		return Info{Label: label, Source: "special"}
	}

	now := time.Now()
	r.mu.RLock()
	entry, ok := r.cache[ip]
	r.mu.RUnlock()

	if ok && now.Before(entry.expiresAt) {
		if r.online && !entry.enriched {
			r.enqueue(ip)
		}
		return entry.info
	}

	// 先查本地离线 ip2region.xdb（微秒级）
	info := Info{Label: "查询中...", Source: "pending"}
	enriched := false
	if r.xdb != nil {
		if raw, err := r.xdb.Search(ip); err == nil && raw != "" {
			parsed := parseXDBRegion(raw)
			if parsed.Label != "" {
				info = parsed
			}
		}
	}

	// 若未开启在线补全，直接固化结果
	if !r.online {
		if info.Source == "pending" {
			info.Label = "未知归属地"
			info.Source = "unknown"
		}
		enriched = true
	}

	r.mu.Lock()
	r.cache[ip] = cacheEntry{
		info:      info,
		expiresAt: now.Add(r.cacheTTL),
		enriched:  enriched,
	}
	r.mu.Unlock()

	if r.online {
		r.enqueue(ip)
	}
	return info
}

func (r *Resolver) enqueue(ip string) {
	r.mu.Lock()
	if r.inflight[ip] {
		r.mu.Unlock()
		return
	}
	r.inflight[ip] = true
	r.mu.Unlock()

	select {
	case r.queue <- ip:
	default:
		r.mu.Lock()
		delete(r.inflight, ip)
		r.mu.Unlock()
	}
}

func (r *Resolver) worker() {
	ticker := time.NewTicker(r.minGap)
	defer ticker.Stop()

	for {
		select {
		case <-r.stopCh:
			return
		case ip := <-r.queue:
			select {
			case <-r.stopCh:
				return
			case <-ticker.C:
			}

			onlineInfo, err := r.fetchOnline(ip)
			r.mu.Lock()
			delete(r.inflight, ip)
			if err == nil && onlineInfo.Label != "" {
				// 合并：若 xdb 已有更准确的国内省市，可补充经纬度/ASN/代理标记
				if prev, ok := r.cache[ip]; ok && prev.info.Source == "xdb" {
					onlineInfo = mergeInfo(prev.info, onlineInfo)
				}
				r.cache[ip] = cacheEntry{
					info:      onlineInfo,
					expiresAt: time.Now().Add(r.cacheTTL),
					enriched:  true,
				}
				r.mu.Unlock()
				if r.onUpdate != nil {
					r.onUpdate()
				}
			} else {
				// 失败时短暂缓存，避免反复打上游
				if prev, ok := r.cache[ip]; ok {
					if prev.info.Source == "pending" {
						prev.info.Label = "未知归属地"
						prev.info.Source = "unknown"
					}
					prev.expiresAt = time.Now().Add(5 * time.Minute)
					prev.enriched = true
					r.cache[ip] = prev
				}
				r.mu.Unlock()
			}
		}
	}
}

func (r *Resolver) fetchOnline(ip string) (Info, error) {
	switch r.onlineSource {
	case "ipinfo":
		return r.fetchIPInfo(ip)
	case "ip-api":
		return r.fetchIPAPI(ip)
	default:
		// auto：若配置了 ipinfo Token 优先用 ipinfo，否则用免费支持中文的 ip-api
		if r.ipinfoToken != "" {
			if info, err := r.fetchIPInfo(ip); err == nil {
				return info, nil
			}
		}
		return r.fetchIPAPI(ip)
	}
}

func (r *Resolver) fetchIPAPI(ip string) (Info, error) {
	u := fmt.Sprintf("http://ip-api.com/json/%s?lang=%s&fields=status,country,regionName,city,district,isp,org,as,lat,lon,proxy,hosting,mobile",
		url.PathEscape(ip), url.QueryEscape(r.lang))
	resp, err := r.client.Get(u)
	if err != nil {
		return Info{}, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
	if err != nil {
		return Info{}, err
	}
	var res struct {
		Status     string  `json:"status"`
		Country    string  `json:"country"`
		RegionName string  `json:"regionName"`
		City       string  `json:"city"`
		District   string  `json:"district"`
		ISP        string  `json:"isp"`
		Org        string  `json:"org"`
		AS         string  `json:"as"`
		Lat        float64 `json:"lat"`
		Lon        float64 `json:"lon"`
		Proxy      bool    `json:"proxy"`
		Hosting    bool    `json:"hosting"`
		Mobile     bool    `json:"mobile"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return Info{}, err
	}
	if res.Status != "success" {
		return Info{}, fmt.Errorf("ip-api status=%s", res.Status)
	}

	isp := res.ISP
	if isp == "" {
		isp = res.Org
	}
	info := Info{
		Country:  res.Country,
		Region:   res.RegionName,
		City:     res.City,
		District: res.District,
		ISP:      isp,
		ASN:      res.AS,
		Lat:      res.Lat,
		Lon:      res.Lon,
		Proxy:    res.Proxy,
		Hosting:  res.Hosting,
		Mobile:   res.Mobile,
		Source:   "ip-api",
	}
	info.Label = formatLabel(info)
	return info, nil
}

func (r *Resolver) fetchIPInfo(ip string) (Info, error) {
	u := fmt.Sprintf("https://ipinfo.io/%s/json", url.PathEscape(ip))
	if r.ipinfoToken != "" {
		u += "?token=" + url.QueryEscape(r.ipinfoToken)
	}
	resp, err := r.client.Get(u)
	if err != nil {
		return Info{}, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
	if err != nil {
		return Info{}, err
	}
	var res struct {
		Country string `json:"country"`
		Region  string `json:"region"`
		City    string `json:"city"`
		Org     string `json:"org"`
		Loc     string `json:"loc"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return Info{}, err
	}

	info := Info{
		Country: res.Country,
		Region:  res.Region,
		City:    res.City,
		ASN:     res.Org,
		Source:  "ipinfo",
	}
	if res.Loc != "" {
		fmt.Sscanf(res.Loc, "%f,%f", &info.Lat, &info.Lon)
	}
	info.Label = formatLabel(info)
	return info, nil
}

func parseXDBRegion(raw string) Info {
	// ip2region v2 默认格式：国家|区域|省份|城市|ISP（0 表示空）
	parts := strings.Split(raw, "|")
	clean := func(i int) string {
		if i >= len(parts) {
			return ""
		}
		v := strings.TrimSpace(parts[i])
		if v == "0" {
			return ""
		}
		return v
	}

	info := Info{
		Country: clean(0),
		Region:  clean(2),
		City:    clean(3),
		ISP:     clean(4),
		Source:  "xdb",
	}
	info.Label = formatLabel(info)
	return info
}

func mergeInfo(baseXDB, online Info) Info {
	out := online
	// 优先保留中文/细粒度字段，空字段互相补全
	if out.District == "" && baseXDB.District != "" {
		out.District = baseXDB.District
	}
	if out.City == "" && baseXDB.City != "" {
		out.City = baseXDB.City
	}
	if out.Region == "" && baseXDB.Region != "" {
		out.Region = baseXDB.Region
	}
	if out.Country == "" && baseXDB.Country != "" {
		out.Country = baseXDB.Country
	}
	if out.ISP == "" && baseXDB.ISP != "" {
		out.ISP = baseXDB.ISP
	}
	out.Source = "xdb+" + online.Source
	out.Label = formatLabel(out)
	return out
}

func formatLabel(info Info) string {
	var parts []string
	seen := map[string]bool{}
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			parts = append(parts, s)
		}
	}
	add(info.Country)
	add(info.Region)
	add(info.City)
	add(info.District)
	label := strings.Join(parts, " · ")
	if info.ISP != "" {
		if label != "" {
			label += " (" + info.ISP + ")"
		} else {
			label = info.ISP
		}
	}
	return label
}
