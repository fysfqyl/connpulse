package collector

// Connection 表示一条实时网络连接记录（跨协议统一模型）
type Connection struct {
	Protocol   string `json:"protocol"`    // 如 TCP, TCP6, UDP, UDP6, ICMP, ICMP6, SCTP, GRE, RAW
	Family     string `json:"family"`      // ipv4 | ipv6
	RemoteIP   string `json:"-"`           // 原始远端 IP（永不直接序列化暴露）
	RemotePort int    `json:"remote_port"` // 无端口协议为 0
	LocalIP    string `json:"-"`           // 本地 IP（管理员按需查看）
	LocalPort  int    `json:"local_port"`  // 无端口协议为 0
	State      string `json:"state"`       // 如 ESTABLISHED, SYN_RECV, TIME_WAIT, ASSURED, UNREPLIED
	Source     string `json:"source"`      // conntrack | proc | netstat | demo
}

// Options 控制采集过滤行为
type Options struct {
	IncludeLoopback  bool
	IncludePrivate   bool
	ExcludePorts     map[int]bool
	IncludeProtocols map[string]bool
	Demo             bool
}
