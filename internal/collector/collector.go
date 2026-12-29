package collector

import (
	"fmt"
	"math/rand"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"
)

// Collector 负责按平台采集实时全协议连接并执行过滤与去重
type Collector struct {
	opts      Options
	demoMu    sync.Mutex
	demoSeed  int64
	demoPool  []Connection
	demoTicks int
}

// New 创建采集器
func New(opts Options) *Collector {
	c := &Collector{
		opts:     opts,
		demoSeed: time.Now().UnixNano(),
	}
	if opts.Demo {
		c.initDemoPool()
	}
	return c
}

// Snapshot 采集当前所有符合条件的活跃连接
func (c *Collector) Snapshot() ([]Connection, []string, error) {
	if c.opts.Demo {
		conns := c.demoSnapshot()
		return c.filterAndSort(conns), []string{"demo"}, nil
	}

	raw, sources, err := collectPlatform(c.opts)
	return c.filterAndSort(raw), sources, err
}

func (c *Collector) filterAndSort(in []Connection) []Connection {
	seen := make(map[string]Connection, len(in))

	for _, conn := range in {
		addr, err := netip.ParseAddr(strings.TrimSpace(conn.RemoteIP))
		if err != nil || !addr.IsValid() {
			continue
		}
		// 规范化 IPv4-mapped IPv6（例如 ::ffff:1.2.3.4 -> 1.2.3.4）
		if addr.Is4In6() {
			addr = addr.Unmap()
		}
		conn.RemoteIP = addr.String()
		if addr.Is4() {
			conn.Family = "ipv4"
		} else {
			conn.Family = "ipv6"
		}

		// 过滤未指定地址（如 0.0.0.0 / ::）
		if addr.IsUnspecified() {
			continue
		}
		// 过滤回环地址
		if !c.opts.IncludeLoopback && addr.IsLoopback() {
			continue
		}
		// 过滤内网地址（含 RFC1918 / ULA / LinkLocal / RFC6598 CGNAT 100.64.0.0/10）
		if !c.opts.IncludePrivate && isInternalAddr(addr) {
			continue
		}
		// 过滤指定本地端口
		if conn.LocalPort > 0 && c.opts.ExcludePorts[conn.LocalPort] {
			continue
		}
		// 规范化协议名
		conn.Protocol = strings.ToUpper(strings.TrimSpace(conn.Protocol))
		if conn.Protocol == "" {
			conn.Protocol = "UNKNOWN"
		}
		// 过滤协议白名单
		if len(c.opts.IncludeProtocols) > 0 {
			baseProto := strings.TrimSuffix(conn.Protocol, "6")
			if !c.opts.IncludeProtocols[conn.Protocol] && !c.opts.IncludeProtocols[baseProto] {
				continue
			}
		}

		// 以协议 + 远端IP + 远端端口 + 本地端口 去重，优先保留 conntrack 信息
		key := fmt.Sprintf("%s|%s|%d|%d", conn.Protocol, conn.RemoteIP, conn.RemotePort, conn.LocalPort)
		if existing, ok := seen[key]; ok {
			if existing.Source != "conntrack" && conn.Source == "conntrack" {
				seen[key] = conn
			} else if existing.State == "" && conn.State != "" {
				seen[key] = conn
			}
			continue
		}
		seen[key] = conn
	}

	out := make([]Connection, 0, len(seen))
	for _, conn := range seen {
		out = append(out, conn)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Protocol != out[j].Protocol {
			return out[i].Protocol < out[j].Protocol
		}
		if out[i].RemoteIP != out[j].RemoteIP {
			return out[i].RemoteIP < out[j].RemoteIP
		}
		return out[i].LocalPort < out[j].LocalPort
	})
	return out
}

var cgnatPrefix = netip.MustParsePrefix("100.64.0.0/10")

func isInternalAddr(addr netip.Addr) bool {
	if addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() {
		return true
	}
	if addr.Is4() && cgnatPrefix.Contains(addr) {
		return true
	}
	return false
}

func (c *Collector) initDemoPool() {
	c.demoPool = []Connection{
		{Protocol: "TCP", RemoteIP: "112.96.173.45", RemotePort: 54321, LocalIP: "10.0.0.5", LocalPort: 443, State: "ESTABLISHED", Source: "demo"},
		{Protocol: "TCP", RemoteIP: "180.101.50.242", RemotePort: 49210, LocalIP: "10.0.0.5", LocalPort: 443, State: "ESTABLISHED", Source: "demo"},
		{Protocol: "UDP", RemoteIP: "39.156.66.10", RemotePort: 51820, LocalIP: "10.0.0.5", LocalPort: 51820, State: "ASSURED", Source: "demo"},
		{Protocol: "TCP", RemoteIP: "123.125.114.144", RemotePort: 61022, LocalIP: "10.0.0.5", LocalPort: 22, State: "ESTABLISHED", Source: "demo"},
		{Protocol: "ICMP", RemoteIP: "8.8.8.8", RemotePort: 0, LocalIP: "10.0.0.5", LocalPort: 0, State: "ACTIVE", Source: "demo"},
		{Protocol: "TCP6", RemoteIP: "2409:8a55:1234:5678::1a", RemotePort: 44123, LocalIP: "::", LocalPort: 443, State: "ESTABLISHED", Source: "demo"},
		{Protocol: "UDP6", RemoteIP: "2001:4860:4860::8888", RemotePort: 53, LocalIP: "::", LocalPort: 53, State: "ASSURED", Source: "demo"},
		{Protocol: "SCTP", RemoteIP: "101.226.103.106", RemotePort: 38412, LocalIP: "10.0.0.5", LocalPort: 38412, State: "ESTABLISHED", Source: "demo"},
		{Protocol: "TCP", RemoteIP: "1.1.1.1", RemotePort: 443, LocalIP: "10.0.0.5", LocalPort: 41230, State: "TIME_WAIT", Source: "demo"},
		{Protocol: "GRE", RemoteIP: "198.51.100.24", RemotePort: 0, LocalIP: "10.0.0.5", LocalPort: 0, State: "ASSURED", Source: "demo"},
	}
}

func (c *Collector) demoSnapshot() []Connection {
	c.demoMu.Lock()
	defer c.demoMu.Unlock()

	c.demoTicks++
	r := rand.New(rand.NewSource(c.demoSeed + int64(c.demoTicks/2)))
	out := make([]Connection, 0, len(c.demoPool))
	for _, item := range c.demoPool {
		if r.Float64() < 0.85 {
			out = append(out, item)
		}
	}
	return out
}
