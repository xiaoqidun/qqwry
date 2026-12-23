package qqwry

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net/netip"
	"time"
)

const (
	ipdbFlagIPv4 uint16 = 0x01
	ipdbFlagIPv6 uint16 = 0x02
)

// ipdbMeta 表示IPDB文件头JSON元数据
type ipdbMeta struct {
	Languages map[string]int `json:"languages"`
	Fields    []string       `json:"fields"`
	Build     int64          `json:"build"`
	NodeCount int            `json:"node_count"`
	TotalSize int            `json:"total_size"`
	IPVersion uint16         `json:"ip_version"`
}

// ipdbEngine 纯Go原生IPDB格式IP查询引擎
type ipdbEngine struct {
	data       []byte
	buildUnix  int64
	langOffset int
	fieldCount int
	nodeCount  uint32
	nodeBytes  uint32
	v4Offset   uint32
	isIPv4     bool
	isIPv6     bool
}

// newIPDBEngine 解析并构建纯Go原生IPDB格式IP查询引擎
// 入参: body IPDB数据库原始字节切片, language 目标语言标识
// 返回: *ipdbEngine 引擎实例, error 解析错误
func newIPDBEngine(body []byte, language string) (*ipdbEngine, error) {
	if len(body) < 4 {
		return nil, ErrInvalidData
	}
	metaLen := uint64(binary.BigEndian.Uint32(body[0:4]))
	if metaLen == 0 || 4+metaLen > uint64(len(body)) {
		return nil, ErrInvalidData
	}
	var meta ipdbMeta
	if err := json.Unmarshal(body[4:4+metaLen], &meta); err != nil {
		return nil, ErrInvalidData
	}
	if meta.NodeCount <= 0 || meta.TotalSize <= 0 || len(meta.Languages) == 0 || len(meta.Fields) == 0 {
		return nil, ErrInvalidData
	}
	if 4+metaLen+uint64(meta.TotalSize) != uint64(len(body)) {
		return nil, ErrInvalidData
	}
	nodeBytes := uint64(meta.NodeCount) * 8
	if nodeBytes > uint64(meta.TotalSize) {
		return nil, ErrInvalidData
	}
	if language == "" {
		language = defaultLanguage
	}
	langOffset, ok := meta.Languages[language]
	if !ok || langOffset < 0 {
		return nil, ErrUnsupportedLanguage
	}
	e := &ipdbEngine{
		data:       body[4+metaLen:],
		buildUnix:  meta.Build,
		langOffset: langOffset,
		fieldCount: len(meta.Fields),
		nodeCount:  uint32(meta.NodeCount),
		nodeBytes:  uint32(nodeBytes),
		isIPv4:     (meta.IPVersion & ipdbFlagIPv4) == ipdbFlagIPv4,
		isIPv6:     (meta.IPVersion & ipdbFlagIPv6) == ipdbFlagIPv6,
	}
	node := uint32(0)
	for i := 0; i < 96 && node < e.nodeCount; i++ {
		if i >= 80 {
			node = e.readNode(node, 1)
		} else {
			node = e.readNode(node, 0)
		}
	}
	e.v4Offset = node
	return e, nil
}

// format 返回IPDB格式标识
// 返回: string 格式标识
func (e *ipdbEngine) format() string {
	return FormatIPDB
}

// buildTime 返回IPDB构建时间（UTC）
// 返回: time.Time 构建时间
func (e *ipdbEngine) buildTime() time.Time {
	if e.buildUnix <= 0 {
		return time.Time{}
	}
	return time.Unix(e.buildUnix, 0).UTC()
}

// supportsIPv4 返回IPDB是否支持IPv4查询
// 返回: bool 是否支持IPv4
func (e *ipdbEngine) supportsIPv4() bool {
	return e.isIPv4
}

// supportsIPv6 返回IPDB是否支持IPv6查询
// 返回: bool 是否支持IPv6
func (e *ipdbEngine) supportsIPv6() bool {
	return e.isIPv6
}

// readNode 读取二进制前缀树指定节点的左子节点或右子节点索引
// 入参: node 当前节点索引, bit 分支比特位（0或1）
// 返回: uint32 下一个节点索引
func (e *ipdbEngine) readNode(node uint32, bit uint32) uint32 {
	off := uint64(node)*8 + uint64(bit)*4
	return binary.BigEndian.Uint32(e.data[off : off+4])
}

// findNode4 在IPDB前缀树中查找IPv4对应的数据节点
// 入参: ip4 4字节IPv4地址
// 返回: uint32 命中节点值, error 查找错误
func (e *ipdbEngine) findNode4(ip4 [4]byte) (uint32, error) {
	node := e.v4Offset
	for i := 0; i < 32 && node < e.nodeCount; i++ {
		bit := uint32((ip4[i>>3] >> (7 - uint(i&7))) & 1)
		node = e.readNode(node, bit)
	}
	if node > e.nodeCount {
		return node, nil
	}
	return 0, ErrIPNotFound
}

// findNode6 在IPDB前缀树中查找IPv6对应的数据节点
// 入参: ip16 16字节IPv6地址
// 返回: uint32 命中节点值, error 查找错误
func (e *ipdbEngine) findNode6(ip16 [16]byte) (uint32, error) {
	node := uint32(0)
	for i := 0; i < 128 && node < e.nodeCount; i++ {
		bit := uint32((ip16[i>>3] >> (7 - uint(i&7))) & 1)
		node = e.readNode(node, bit)
	}
	if node > e.nodeCount {
		return node, nil
	}
	return 0, ErrIPNotFound
}

// resolve 从数据区解析指定节点对应的原始UTF-8记录切片
// 入参: node 命中节点值
// 返回: []byte 原始制表符分隔记录, error 边界或数据错误
func (e *ipdbEngine) resolve(node uint32) ([]byte, error) {
	resolved := uint64(node-e.nodeCount) + uint64(e.nodeBytes)
	if resolved+2 > uint64(len(e.data)) {
		return nil, ErrInvalidData
	}
	size := uint64(binary.BigEndian.Uint16(e.data[resolved : resolved+2]))
	if resolved+2+size > uint64(len(e.data)) {
		return nil, ErrInvalidData
	}
	return e.data[resolved+2 : resolved+2+size], nil
}

// extractPair 从制表符分隔记录中提取目标语言的前两列（地址与运营商）
// 入参: record 原始记录字节切片
// 返回: addrText 地址字符串, ispText 运营商字符串, err 格式错误
func (e *ipdbEngine) extractPair(record []byte) (addrText string, ispText string, err error) {
	rest := record
	for i := 0; i < e.langOffset; i++ {
		idx := bytes.IndexByte(rest, '\t')
		if idx < 0 {
			return "", "", ErrInvalidData
		}
		rest = rest[idx+1:]
	}
	var rawAddr, rawISP []byte
	remFields := e.fieldCount
	if remFields > 0 {
		if idx := bytes.IndexByte(rest, '\t'); idx >= 0 {
			rawAddr = rest[:idx]
			rest = rest[idx+1:]
		} else {
			if remFields > 1 {
				return "", "", ErrInvalidData
			}
			rawAddr = rest
			rest = nil
		}
		remFields--
	}
	if remFields > 0 {
		if idx := bytes.IndexByte(rest, '\t'); idx >= 0 {
			rawISP = rest[:idx]
			rest = rest[idx+1:]
		} else {
			if remFields > 1 {
				return "", "", ErrInvalidData
			}
			rawISP = rest
			rest = nil
		}
		remFields--
	}
	for remFields > 1 {
		idx := bytes.IndexByte(rest, '\t')
		if idx < 0 {
			return "", "", ErrInvalidData
		}
		rest = rest[idx+1:]
		remFields--
	}
	if len(rawAddr) > 0 {
		addrText = string(rawAddr)
	}
	if len(rawISP) > 0 {
		ispText = string(rawISP)
	}
	return addrText, ispText, nil
}

// query 从IPDB数据库查询IP位置信息
// 入参: addr 已解析的IP地址, rawIP 原始IP字符串
// 返回: Location 位置信息, error 查询错误
func (e *ipdbEngine) query(addr netip.Addr, rawIP string) (Location, error) {
	addr = addr.Unmap()
	var node uint32
	var err error
	if addr.Is4() {
		if !e.isIPv4 {
			return Location{}, ErrUnsupportedIPv4
		}
		node, err = e.findNode4(addr.As4())
	} else {
		if !e.isIPv6 {
			return Location{}, ErrUnsupportedIPv6
		}
		node, err = e.findNode6(addr.As16())
	}
	if err != nil {
		return Location{}, err
	}
	record, err := e.resolve(node)
	if err != nil {
		return Location{}, err
	}
	addrText, ispText, err := e.extractPair(record)
	if err != nil {
		return Location{}, err
	}
	return splitLocation(addrText, ispText, rawIP), nil
}
