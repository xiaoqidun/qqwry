package qqwry

import (
	"bytes"
	"encoding/binary"
	"math"
	"net/netip"
	"time"
)

const (
	datIndexLen   = 7
	redirectMode1 = 0x01
	redirectMode2 = 0x02
)

var cz88Flag = []byte("CZ88.NET")

// datEngine 纯Go原生DAT格式IP查询引擎
type datEngine struct {
	data       []byte
	dataLen    uint32
	indexStart uint32
	indexCount uint32
}

// parseDATHeader 解析并校验纯真DAT文件头与索引区信息
// 入参: body 数据库原始字节切片
// 返回: indexStart 索引起始偏移, indexCount 索引条目数, ok 是否合法
func parseDATHeader(body []byte) (indexStart uint32, indexCount uint32, ok bool) {
	if len(body) < 8 || uint64(len(body)) > math.MaxUint32 {
		return 0, 0, false
	}
	dataLen := uint32(len(body))
	indexStart = binary.LittleEndian.Uint32(body[0:4])
	indexEnd := binary.LittleEndian.Uint32(body[4:8])
	if indexStart > indexEnd || uint64(indexEnd)+datIndexLen > uint64(dataLen) || (indexEnd-indexStart)%datIndexLen != 0 {
		return 0, 0, false
	}
	return indexStart, (indexEnd-indexStart)/datIndexLen + 1, true
}

// isValidDATHeader 校验字节切片是否满足纯真DAT文件头与索引表约束
// 入参: body 数据库原始字节切片
// 返回: bool 是否合法
func isValidDATHeader(body []byte) bool {
	_, _, ok := parseDATHeader(body)
	return ok
}

// newDATEngine 创建并校验DAT格式IP查询引擎
// 入参: body DAT数据库原始字节切片
// 返回: *datEngine 引擎实例, error 校验错误
func newDATEngine(body []byte) (*datEngine, error) {
	indexStart, indexCount, ok := parseDATHeader(body)
	if !ok {
		return nil, ErrInvalidData
	}
	return &datEngine{
		data:       body,
		dataLen:    uint32(len(body)),
		indexStart: indexStart,
		indexCount: indexCount,
	}, nil
}

// byte3ToUInt32 将3字节切片转换为uint32
// 入参: data 3字节切片
// 返回: uint32 转换后的值
func byte3ToUInt32(data []byte) uint32 {
	return uint32(data[0]) | uint32(data[1])<<8 | uint32(data[2])<<16
}

// format 返回DAT格式标识
// 返回: string 格式标识
func (e *datEngine) format() string {
	return FormatDAT
}

// buildTime 返回DAT构建时间（DAT格式不含时间戳，返回零值）
// 返回: time.Time 零值时间
func (e *datEngine) buildTime() time.Time {
	return time.Time{}
}

// supportsIPv4 返回DAT格式支持IPv4
// 返回: bool true
func (e *datEngine) supportsIPv4() bool {
	return true
}

// supportsIPv6 返回DAT格式不支持IPv6
// 返回: bool false
func (e *datEngine) supportsIPv6() bool {
	return false
}

// readUint24 读取指定偏移处的3字节无符号整数
// 入参: pos 偏移位置
// 返回: val 数值, ok 是否合法
func (e *datEngine) readUint24(pos uint32) (val uint32, ok bool) {
	if pos > e.dataLen || e.dataLen-pos < 3 {
		return 0, false
	}
	return byte3ToUInt32(e.data[pos : pos+3]), true
}

// readBytes 读取指定偏移处以0结尾的字节切片
// 入参: pos 偏移位置
// 返回: data 字节切片, next 下一个偏移位置
func (e *datEngine) readBytes(pos uint32) (data []byte, next uint32) {
	if pos >= e.dataLen {
		return nil, e.dataLen
	}
	end := bytes.IndexByte(e.data[pos:], 0)
	if end < 0 {
		return e.data[pos:], e.dataLen
	}
	return e.data[pos : pos+uint32(end)], pos + uint32(end) + 1
}

// findOffset 在DAT索引区中通过二分查找定位IP对应的记录偏移
// 入参: ip32 大端表示的IPv4整数
// 返回: offset 记录偏移, ok 是否命中有效记录
func (e *datEngine) findOffset(ip32 uint32) (offset uint32, ok bool) {
	low, high := uint32(0), e.indexCount-1
	for low < high {
		mid := low + (high-low+1)>>1
		pos := e.indexStart + mid*datIndexLen
		if binary.LittleEndian.Uint32(e.data[pos:pos+4]) <= ip32 {
			low = mid
		} else {
			high = mid - 1
		}
	}
	pos := e.indexStart + low*datIndexLen
	if binary.LittleEndian.Uint32(e.data[pos:pos+4]) > ip32 {
		return 0, false
	}
	offset = byte3ToUInt32(e.data[pos+4 : pos+7])
	if offset == 0 || offset >= e.dataLen || e.dataLen-offset <= 4 || binary.LittleEndian.Uint32(e.data[offset:offset+4]) < ip32 {
		return 0, false
	}
	return offset, true
}

// readISP 读取并解码指定偏移处的运营商信息，自动处理重定向与CZ88占位符
// 入参: pos 运营商字段偏移
// 返回: string 运营商名称
func (e *datEngine) readISP(pos uint32) string {
	if pos == 0 || pos >= e.dataLen {
		return ""
	}
	mode := e.data[pos]
	if mode == redirectMode1 || mode == redirectMode2 {
		pos, _ = e.readUint24(pos + 1)
	}
	if pos == 0 || pos >= e.dataLen {
		return ""
	}
	rawISP, _ := e.readBytes(pos)
	if len(rawISP) == 0 || bytes.Contains(rawISP, cz88Flag) {
		return ""
	}
	return decodeGB18030(rawISP)
}

// query 从DAT数据库查询IP位置信息
// 入参: addr 已解析的IP地址, rawIP 原始IP字符串
// 返回: Location 位置信息, error 查询错误
func (e *datEngine) query(addr netip.Addr, rawIP string) (Location, error) {
	addr = addr.Unmap()
	if !addr.Is4() {
		return Location{}, ErrInvalidIPv4
	}
	ip4 := addr.As4()
	offset, ok := e.findOffset(binary.BigEndian.Uint32(ip4[:]))
	if !ok {
		return Location{}, ErrIPNotFound
	}
	posM := offset + 4
	var rawAddr []byte
	var ispPos uint32
	switch e.data[posM] {
	case redirectMode1:
		posC, valid := e.readUint24(posM + 1)
		if !valid || posC >= e.dataLen {
			return Location{}, ErrInvalidData
		}
		if e.data[posC] == redirectMode2 {
			posCA, valid := e.readUint24(posC + 1)
			if !valid {
				return Location{}, ErrInvalidData
			}
			rawAddr, _ = e.readBytes(posCA)
			ispPos = posC + 4
		} else {
			rawAddr, ispPos = e.readBytes(posC)
		}
	case redirectMode2:
		posCA, valid := e.readUint24(posM + 1)
		if !valid {
			return Location{}, ErrInvalidData
		}
		rawAddr, _ = e.readBytes(posCA)
		ispPos = offset + 8
	default:
		rawAddr, ispPos = e.readBytes(posM)
	}
	var addrText string
	if len(rawAddr) > 0 {
		addrText = decodeGB18030(rawAddr)
	}
	return splitLocation(addrText, e.readISP(ispPos), rawIP), nil
}
