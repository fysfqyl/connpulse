//go:build linux

package collector

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"strings"
)

// Linux 平台采用双通道采集：
// 1. /proc/net/nf_conntrack（或 ip_conntrack）：覆盖 TCP/UDP/ICMP/ICMPv6/SCTP/DCCP/GRE/ESP 等全协议
// 2. /proc/net/{tcp,tcp6,udp,udp6,raw,raw6,icmp,icmp6}：无 conntrack 或容器受限时的兜底
func collectPlatform(_ Options) ([]Connection, []string, error) {
	var (
		all     []Connection
		sources []string
		lastErr error
	)

	// 1. 优先读取 nf_conntrack / ip_conntrack
	for _, ctPath := range []string{"/proc/net/nf_conntrack", "/proc/net/ip_conntrack"} {
		conns, err := parseConntrack(ctPath)
		if err == nil {
			all = append(all, conns...)
			sources = append(sources, "conntrack")
			break
		}
		lastErr = err
	}

	// 2. 读取 /proc/net/* socket 表（补充与兜底）
	procFiles := []struct {
		path  string
		proto string
		isTCP bool
	}{
		{"/proc/net/tcp", "TCP", true},
		{"/proc/net/tcp6", "TCP6", true},
		{"/proc/net/udp", "UDP", false},
		{"/proc/net/udp6", "UDP6", false},
		{"/proc/net/raw", "RAW", false},
		{"/proc/net/raw6", "RAW6", false},
		{"/proc/net/icmp", "ICMP", false},
		{"/proc/net/icmp6", "ICMP6", false},
	}

	procFound := false
	for _, pf := range procFiles {
		conns, err := parseProcNet(pf.path, pf.proto, pf.isTCP)
		if err == nil {
			procFound = true
			all = append(all, conns...)
		}
	}
	if procFound {
		sources = append(sources, "proc")
	}

	if len(sources) == 0 {
		return nil, nil, fmt.Errorf("无法读取连接信息: %w", lastErr)
	}
	return all, sources, nil
}

// parseConntrack 解析内核连接追踪表，支持 TCP/UDP/ICMP/SCTP/GRE/ESP/DCCP 等所有协议
func parseConntrack(path string) ([]Connection, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var res []Connection
	scanner := bufio.NewScanner(f)
	// 单行可能较长，扩大 buffer
	buf := make([]byte, 0, 64*1024)
	scanner.Buffer(buf, 512*1024)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}

		// 典型格式（nf_conntrack）：
		// ipv4 2 tcp 6 431999 ESTABLISHED src=1.2.3.4 dst=5.6.7.8 sport=12345 dport=443 ... [ASSURED]
		// ipv4 2 icmp 1 29 src=1.2.3.4 dst=5.6.7.8 type=8 code=0 id=123 ...
		idx := 0
		if fields[0] == "ipv4" || fields[0] == "ipv6" {
			idx = 2
		}
		if idx >= len(fields) {
			continue
		}
		proto := strings.ToUpper(fields[idx])
		if fields[0] == "ipv6" && (proto == "TCP" || proto == "UDP" || proto == "ICMP") {
			proto = proto + "6"
		}

		var (
			srcIP, dstIP string
			sPort, dPort int
			state        string
			assured      bool
			unreplied    bool
		)

		// 只取第一组（original tuple）的 src/dst/sport/dport
		for i := idx + 2; i < len(fields); i++ {
			tok := fields[i]
			switch {
			case strings.HasPrefix(tok, "src=") && srcIP == "":
				srcIP = strings.TrimPrefix(tok, "src=")
			case strings.HasPrefix(tok, "dst=") && dstIP == "":
				dstIP = strings.TrimPrefix(tok, "dst=")
			case strings.HasPrefix(tok, "sport=") && sPort == 0:
				sPort, _ = strconv.Atoi(strings.TrimPrefix(tok, "sport="))
			case strings.HasPrefix(tok, "dport=") && dPort == 0:
				dPort, _ = strconv.Atoi(strings.TrimPrefix(tok, "dport="))
			case tok == "[ASSURED]":
				assured = true
			case tok == "[UNREPLIED]":
				unreplied = true
			case state == "" && !strings.Contains(tok, "=") && !strings.HasPrefix(tok, "[") && isKnownState(tok):
				state = tok
			}
		}

		if srcIP == "" || dstIP == "" {
			continue
		}

		if state == "" {
			if assured {
				state = "ASSURED"
			} else if unreplied {
				state = "UNREPLIED"
			} else {
				state = "ACTIVE"
			}
		}

		// 以对端 IP 作为 RemoteIP（若本机视角未知，优先将源地址视为连接发起方，也可同时区分内网）
		remoteIP, localIP := pickRemoteAndLocal(srcIP, dstIP)
		remotePort, localPort := sPort, dPort
		if remoteIP == dstIP {
			remotePort, localPort = dPort, sPort
		}

		res = append(res, Connection{
			Protocol:   proto,
			RemoteIP:   remoteIP,
			RemotePort: remotePort,
			LocalIP:    localIP,
			LocalPort:  localPort,
			State:      state,
			Source:     "conntrack",
		})
	}
	return res, scanner.Err()
}

func isKnownState(s string) bool {
	switch s {
	case "ESTABLISHED", "SYN_SENT", "SYN_RECV", "FIN_WAIT", "TIME_WAIT", "CLOSE", "CLOSE_WAIT", "LAST_ACK", "LISTEN":
		return true
	default:
		return false
	}
}

// pickRemoteAndLocal 根据公网/内网属性尽量准确判断远端 IP 与本机 IP
func pickRemoteAndLocal(src, dst string) (remote, local string) {
	sa, serr := netip.ParseAddr(src)
	da, derr := netip.ParseAddr(dst)
	if serr != nil || derr != nil {
		return src, dst
	}
	srcPriv := sa.IsPrivate() || sa.IsLoopback() || sa.IsLinkLocalUnicast()
	dstPriv := da.IsPrivate() || da.IsLoopback() || da.IsLinkLocalUnicast()
	if srcPriv && !dstPriv {
		return dst, src
	}
	return src, dst
}

// parseProcNet 解析 /proc/net/{tcp,tcp6,udp,udp6,raw,raw6,icmp,icmp6}
func parseProcNet(path, proto string, isTCP bool) ([]Connection, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var res []Connection
	scanner := bufio.NewScanner(f)
	first := true
	for scanner.Scan() {
		if first {
			first = false
			continue // 跳过表头
		}
		fields := strings.Fields(scanner.Text())
		if len(fields) < 4 {
			continue
		}

		localIP, localPort, err := parseHexAddrPort(fields[1])
		if err != nil {
			continue
		}
		remoteIP, remotePort, err := parseHexAddrPort(fields[2])
		if err != nil {
			continue
		}

		stateHex := fields[3]
		state := mapProcState(stateHex, isTCP)
		// 跳过纯监听 socket
		if state == "LISTEN" {
			continue
		}

		res = append(res, Connection{
			Protocol:   proto,
			RemoteIP:   remoteIP,
			RemotePort: remotePort,
			LocalIP:    localIP,
			LocalPort:  localPort,
			State:      state,
			Source:     "proc",
		})
	}
	return res, scanner.Err()
}

func parseHexAddrPort(s string) (string, int, error) {
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return "", 0, fmt.Errorf("invalid addr: %s", s)
	}
	port64, err := strconv.ParseUint(parts[1], 16, 16)
	if err != nil {
		return "", 0, err
	}

	raw, err := hex.DecodeString(parts[0])
	if err != nil {
		return "", 0, err
	}

	switch len(raw) {
	case 4:
		// 小端序 IPv4
		addr := netip.AddrFrom4([4]byte{raw[3], raw[2], raw[1], raw[0]})
		return addr.String(), int(port64), nil
	case 16:
		// Linux /proc/net/*6 是 4 个小端序 uint32
		var b [16]byte
		for i := 0; i < 4; i++ {
			off := i * 4
			b[off+0] = raw[off+3]
			b[off+1] = raw[off+2]
			b[off+2] = raw[off+1]
			b[off+3] = raw[off+0]
		}
		addr := netip.AddrFrom16(b)
		return addr.String(), int(port64), nil
	default:
		return "", 0, fmt.Errorf("unexpected hex addr length: %d", len(raw))
	}
}

func mapProcState(hexState string, isTCP bool) string {
	if !isTCP {
		switch hexState {
		case "01":
			return "ESTABLISHED"
		case "07":
			return "CLOSE"
		default:
			return "ACTIVE"
		}
	}
	switch hexState {
	case "01":
		return "ESTABLISHED"
	case "02":
		return "SYN_SENT"
	case "03":
		return "SYN_RECV"
	case "04":
		return "FIN_WAIT1"
	case "05":
		return "FIN_WAIT2"
	case "06":
		return "TIME_WAIT"
	case "07":
		return "CLOSE"
	case "08":
		return "CLOSE_WAIT"
	case "09":
		return "LAST_ACK"
	case "0A":
		return "LISTEN"
	case "0B":
		return "CLOSING"
	default:
		return "UNKNOWN"
	}
}
