//go:build !linux

package collector

import (
	"bufio"
	"bytes"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// 非 Linux 平台（如 Windows / macOS）通过 netstat 兜底采集 TCP/UDP 连接
func collectPlatform(_ Options) ([]Connection, []string, error) {
	cmd := exec.Command("netstat", "-ano")
	out, err := cmd.Output()
	if err != nil {
		return nil, nil, fmt.Errorf("执行 netstat 失败: %w（可使用 -demo 参数启动演示模式）", err)
	}

	var res []Connection
	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}

		proto := strings.ToUpper(fields[0])
		if proto != "TCP" && proto != "UDP" && proto != "TCP6" && proto != "UDP6" {
			continue
		}

		localIP, localPort, ok1 := splitHostPort(fields[1])
		remoteIP, remotePort, ok2 := splitHostPort(fields[2])
		if !ok1 || !ok2 {
			continue
		}

		state := "ACTIVE"
		if proto == "TCP" || proto == "TCP6" {
			if len(fields) >= 4 {
				state = strings.ToUpper(fields[3])
			}
			if state == "LISTENING" || state == "LISTEN" {
				continue
			}
		}

		if strings.Contains(remoteIP, ":") {
			if proto == "TCP" {
				proto = "TCP6"
			} else if proto == "UDP" {
				proto = "UDP6"
			}
		}

		res = append(res, Connection{
			Protocol:   proto,
			RemoteIP:   remoteIP,
			RemotePort: remotePort,
			LocalIP:    localIP,
			LocalPort:  localPort,
			State:      state,
			Source:     "netstat",
		})
	}
	return res, []string{"netstat"}, scanner.Err()
}

func splitHostPort(s string) (string, int, bool) {
	if s == "*:*" || s == "" {
		return "", 0, false
	}
	// 处理 IPv6: [2001:db8::1]:443
	if strings.HasPrefix(s, "[") {
		idx := strings.LastIndex(s, "]:")
		if idx < 0 {
			return "", 0, false
		}
		ip := s[1:idx]
		port, err := strconv.Atoi(s[idx+2:])
		if err != nil {
			return ip, 0, true
		}
		return ip, port, true
	}

	idx := strings.LastIndex(s, ":")
	if idx < 0 {
		return "", 0, false
	}
	ip := s[:idx]
	portStr := s[idx+1:]
	if portStr == "*" {
		return ip, 0, true
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return "", 0, false
	}
	return ip, port, true
}
