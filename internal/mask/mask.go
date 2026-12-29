package mask

import (
	"fmt"
	"net/netip"
	"strings"
)

// MaskIP 根据配置对 IPv4/IPv6 进行不可逆掩码脱敏
func MaskIP(raw string, keepV4, keepV6 int) string {
	addr, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil || !addr.IsValid() {
		return "***"
	}
	if addr.Is4In6() {
		addr = addr.Unmap()
	}

	if addr.Is4() {
		if keepV4 < 1 {
			keepV4 = 1
		}
		if keepV4 > 3 {
			keepV4 = 3
		}
		octets := addr.As4()
		parts := make([]string, 4)
		for i := 0; i < 4; i++ {
			if i < keepV4 {
				parts[i] = fmt.Sprintf("%d", octets[i])
			} else {
				parts[i] = "*"
			}
		}
		return strings.Join(parts, ".")
	}

	// IPv6：按 16-bit 组展开后保留前 keepV6 组
	if keepV6 < 1 {
		keepV6 = 1
	}
	if keepV6 > 4 {
		keepV6 = 4
	}
	b := addr.As16()
	groups := make([]string, keepV6)
	for i := 0; i < keepV6; i++ {
		val := uint16(b[i*2])<<8 | uint16(b[i*2+1])
		groups[i] = fmt.Sprintf("%x", val)
	}
	return strings.Join(groups, ":") + "::****"
}

// SpecialLabel 判断是否为内网/回环/保留/组播等特殊地址，是则返回可读归属地标签
func SpecialLabel(raw string) (string, bool) {
	addr, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil || !addr.IsValid() {
		return "未知地址", true
	}
	if addr.Is4In6() {
		addr = addr.Unmap()
	}
	if addr.IsLoopback() {
		return "本地回环 (Loopback)", true
	}
	if addr.IsLinkLocalUnicast() {
		return "链路本地地址 (Link-Local)", true
	}
	if addr.IsMulticast() {
		return "组播地址 (Multicast)", true
	}
	if addr.IsUnspecified() {
		return "未指定地址", true
	}
	// RFC 6598 运营商级 NAT: 100.64.0.0/10
	cgnat := netip.MustParsePrefix("100.64.0.0/10")
	if addr.Is4() && cgnat.Contains(addr) {
		return "运营商内网 (CGNAT)", true
	}
	if addr.IsPrivate() {
		return "局域网 / 内网 (Private)", true
	}
	return "", false
}
