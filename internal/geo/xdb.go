package geo

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"os"
)

const (
	xdbHeaderSize        = 256
	xdbVectorIndexRows   = 256
	xdbVectorIndexCols   = 256
	xdbVectorIndexSize   = 8
	xdbSegmentIndexSize  = 14
	xdbVectorBlockLength = xdbVectorIndexRows * xdbVectorIndexCols * xdbVectorIndexSize
)

// XDBSearcher 纯 Go 零依赖的 ip2region v2 (.xdb) 离线查询器（仅支持 IPv4）
// 将整个 xdb 文件加载进内存，查询耗时通常在数微秒内，且并发安全。
type XDBSearcher struct {
	content []byte
}

// LoadXDB 从指定路径加载 ip2region.xdb 文件到内存
func LoadXDB(path string) (*XDBSearcher, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) < xdbHeaderSize+xdbVectorBlockLength {
		return nil, fmt.Errorf("xdb 文件大小异常: %d bytes", len(data))
	}
	return &XDBSearcher{content: data}, nil
}

// Search 查询 IPv4 地址的原始归属地字符串（格式：国家|区域|省份|城市|ISP）
func (s *XDBSearcher) Search(ipStr string) (string, error) {
	if s == nil {
		return "", nil
	}
	addr, err := netip.ParseAddr(ipStr)
	if err != nil || !addr.IsValid() {
		return "", fmt.Errorf("无效 IP: %s", ipStr)
	}
	if addr.Is4In6() {
		addr = addr.Unmap()
	}
	if !addr.Is4() {
		return "", nil // ip2region v2 xdb 仅支持 IPv4
	}

	octets := addr.As4()
	ip := binary.BigEndian.Uint32(octets[:])

	il0 := int(octets[0])
	il1 := int(octets[1])
	idx := il0*xdbVectorIndexCols*xdbVectorIndexSize + il1*xdbVectorIndexSize
	vOff := xdbHeaderSize + idx

	sPtr := binary.LittleEndian.Uint32(s.content[vOff : vOff+4])
	ePtr := binary.LittleEndian.Uint32(s.content[vOff+4 : vOff+8])
	if sPtr == 0 && ePtr == 0 {
		return "", nil
	}

	// 在 segment index 区间二分查找
	dataLen := uint32(0)
	dataPtr := uint32(0)
	l := uint32(0)
	h := (ePtr - sPtr) / xdbSegmentIndexSize
	maxLen := uint32(len(s.content))

	for l <= h {
		m := (l + h) >> 1
		p := sPtr + m*xdbSegmentIndexSize
		if p+xdbSegmentIndexSize > maxLen {
			return "", fmt.Errorf("xdb 索引越界")
		}
		sip := binary.LittleEndian.Uint32(s.content[p : p+4])
		if ip < sip {
			if m == 0 {
				break
			}
			h = m - 1
			continue
		}
		eip := binary.LittleEndian.Uint32(s.content[p+4 : p+8])
		if ip > eip {
			l = m + 1
			continue
		}
		dataLen = uint32(binary.LittleEndian.Uint16(s.content[p+8 : p+10]))
		dataPtr = binary.LittleEndian.Uint32(s.content[p+10 : p+14])
		break
	}

	if dataLen == 0 || dataPtr+dataLen > maxLen {
		return "", nil
	}
	return string(s.content[dataPtr : dataPtr+dataLen]), nil
}
