package qqwry

import (
	"bytes"
	"encoding/binary"
	"math"
	"net/netip"
	"sync"
	"time"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

const (
	datIndexLen   = 7
	redirectMode1 = 0x01
	redirectMode2 = 0x02
)

var (
	cz88Flag           = []byte("CZ88.NET")
	gb18030DecoderPool = sync.Pool{
		New: func() any {
			return &gb18030Decoder{dec: simplifiedchinese.GB18030.NewDecoder()}
		},
	}
)

// gb18030Decoder 可复用的GB18030解码器与缓冲区
type gb18030Decoder struct {
	dec *encoding.Decoder
	buf [256]byte
}

// datEngine 纯Go原生DAT格式IP查询引擎
type datEngine struct {
	data       []byte
	dataLen    uint32
	indexStart uint32
	indexCount uint32
}

// isValidDATHeader 校验字节切片是否满足纯真DAT文件头与索引表约束
// 入参: body 数据库原始字节切片
// 返回: bool 是否合法
func isValidDATHeader(body []byte) bool {
	if len(body) < 8 || uint64(len(body)) > math.MaxUint32 {
		return false
	}
	dataLen := uint32(len(body))
	indexStart := binary.LittleEndian.Uint32(body[0:4])
	indexEnd := binary.LittleEndian.Uint32(body[4:8])
	return indexStart <= indexEnd && uint64(indexEnd)+datIndexLen <= uint64(dataLen) && (indexEnd-indexStart)%datIndexLen == 0
}

// newDATEngine 创建并校验DAT格式IP查询引擎
// 入参: body DAT数据库原始字节切片
// 返回: *datEngine 引擎实例, error 校验错误
func newDATEngine(body []byte) (*datEngine, error) {
	if !isValidDATHeader(body) {
		return nil, ErrInvalidData
	}
	dataLen := uint32(len(body))
	indexStart := binary.LittleEndian.Uint32(body[0:4])
	indexEnd := binary.LittleEndian.Uint32(body[4:8])
	return &datEngine{
		data:       body,
		dataLen:    dataLen,
		indexStart: indexStart,
		indexCount: (indexEnd-indexStart)/datIndexLen + 1,
	}, nil
}

// byte3ToUInt32 将3字节切片转换为uint32
// 入参: data 3字节切片
// 返回: uint32 转换后的值
func byte3ToUInt32(data []byte) uint32 {
	return uint32(data[0]) | uint32(data[1])<<8 | uint32(data[2])<<16
}

// isASCII 判断字节切片是否为纯ASCII编码
// 入参: src 字节切片
// 返回: bool 是否纯ASCII
func isASCII(src []byte) bool {
	for _, b := range src {
		if b >= 0x80 {
			return false
		}
	}
	return true
}

// gb18030Decode 将GB18030编码解码为去除首尾空白的UTF-8字符串
// 入参: src GB18030编码的字节切片
// 返回: string UTF-8编码的字符串
func gb18030Decode(src []byte) string {
	if len(src) == 0 {
		return ""
	}
	if isASCII(src) {
		return string(bytes.TrimSpace(src))
	}
	d := gb18030DecoderPool.Get().(*gb18030Decoder)
	d.dec.Reset()
	nDst, _, err := d.dec.Transform(d.buf[:], src, true)
	if err == nil {
		out := string(bytes.TrimSpace(d.buf[:nDst]))
		gb18030DecoderPool.Put(d)
		return out
	}
	d.dec.Reset()
	outBytes, _, _ := transform.Bytes(d.dec, src)
	gb18030DecoderPool.Put(d)
	return string(bytes.TrimSpace(outBytes))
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

// query 从DAT数据库查询IP位置信息
// 入参: addr 已解析的IP地址, rawIP 原始IP字符串
// 返回: Location 位置信息, error 查询错误
func (e *datEngine) query(addr netip.Addr, rawIP string) (Location, error) {
	addr = addr.Unmap()
	if !addr.Is4() {
		return Location{}, ErrInvalidIPv4
	}
	ip4 := addr.As4()
	ip32 := binary.BigEndian.Uint32(ip4[:])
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
		return Location{}, ErrIPNotFound
	}
	offset := byte3ToUInt32(e.data[pos+4 : pos+7])
	if offset == 0 || offset >= e.dataLen || e.dataLen-offset <= 4 || binary.LittleEndian.Uint32(e.data[offset:offset+4]) < ip32 {
		return Location{}, ErrIPNotFound
	}
	posM := offset + 4
	var rawAddr []byte
	var ispPos uint32
	switch e.data[posM] {
	case redirectMode1:
		posC, ok := e.readUint24(posM + 1)
		if !ok || posC >= e.dataLen {
			return Location{}, ErrInvalidData
		}
		if e.data[posC] == redirectMode2 {
			posCA, ok := e.readUint24(posC + 1)
			if !ok {
				return Location{}, ErrInvalidData
			}
			rawAddr, _ = e.readBytes(posCA)
			ispPos = posC + 4
		} else {
			rawAddr, ispPos = e.readBytes(posC)
		}
	case redirectMode2:
		posCA, ok := e.readUint24(posM + 1)
		if !ok {
			return Location{}, ErrInvalidData
		}
		rawAddr, _ = e.readBytes(posCA)
		ispPos = offset + 8
	default:
		rawAddr, ispPos = e.readBytes(posM)
	}
	var addrText, ispText string
	if len(rawAddr) > 0 {
		addrText = gb18030Decode(rawAddr)
	}
	if ispPos > 0 && ispPos < e.dataLen {
		ispMode := e.data[ispPos]
		if ispMode == redirectMode1 || ispMode == redirectMode2 {
			ispPos, _ = e.readUint24(ispPos + 1)
		}
		if ispPos > 0 && ispPos < e.dataLen {
			rawISP, _ := e.readBytes(ispPos)
			if len(rawISP) > 0 && !bytes.Contains(rawISP, cz88Flag) {
				ispText = gb18030Decode(rawISP)
			}
		}
	}
	return splitLocation(addrText, ispText, rawIP), nil
}
