package qqwry

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"encoding/binary"
	"io"
	"sync"
	"unicode/utf8"
)

const gb18030TableSize = 23940

var (
	gb18030Once   sync.Once
	gb18030Table  [gb18030TableSize]uint16
	gb18030Ranges [][2]uint16
)

const gb18030CompressedData = "" +
	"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" +
	"MVa9OyS7c0r2exs9RhrOf/lBYWKDMGl3FvlHyq/bg55dMUMQqcyT7Dl+Q0whzgn12dIEtljKNeyiqCCKD/luWPdQJkmLcGfuM2xK" +
	"E67h9o4ujpvwRTyqCU7i5ATjOdC18KC6lDfCGKjW8jsNcbnxTQ8iVOrJ0SiFvgkhP4+oDaJzpF2+eN5Vt15KKopESBIQ30hr2b5E" +
	"7hJ/wbO5+2K1n93Kav6q3kPLKY1Nuf/PRanJksXnDh3LOt5L8ekHnTsjEiDJpqyhnj2qsvo9uL9d6E9w83YWR8Wr6bM3i491lHnL" +
	"FQ+yCdocdEGMzYXFCJsAIoRJbJ1JA4ksK3ymfwgmSfaQtFjjTlMsHo9NUsiD5Po2EkjvrnSnMeGPbZkQ63o5ohjV2s5RlnXlGduK" +
	"SqwV9dSdLZqlGmOqOkilcVNgvrteqyPEhIiS6kmhkcvF14Yu4ULJ+BzKr1NUOQiykj68f+HXixapy8dw+AuwkUMpYUwla1BAg7+K" +
	"bic5hpF9TeGBxYJKwVCMaE1Dio7TpvnGvr8FMVYunSo+7OBYMPyrrX/OMAh1dblLdVFlk1mebElDxIqG1QQS66RlXEwhNwHV44N8" +
	"jwf1BUJlE6+dowzjFo6O6GiPUhf4VFBDOovHcNqEMF05dSgXHvz4gNrw3OUcmVofUF00PUOgSaLXuZjvQ/+YhY0YTrg+CrZxmznN" +
	"fSN780ddDqS4bogcV9cbJ+nNld2eEnBbmcmLVyhhd6nu6Zvdbys5tJ8H7BF1XuGGCLzQnpS5fOxV5NWn1IVf9NHVzjIOhlEnpzf4" +
	"8/6ue9KLT/GwXSdB+y4s8wZMbHHSCFNogggr9xIQIsg2veUE4TH1VwyLOmV6bUDEj3GcwUQlu2VoR/MQoyakwz8koiK0PfwSdwip" +
	"kpLGE+6YxfaRDg0QiQ3eQ/Inuqmfm/42xyP81NiKysnCZKop6Kpf1/sr1R/qb4rJNj/d6PDmwe+ZN7pCu49oySrZd4pTjnyw9ZxT" +
	"jTzGztvIkTXzAM0ZURIieHo0rJZTYpbAOCiAU35tqnrWl/w22t2b6Jps6ri9IhndFM12q9X2JsPmnq5hSeWePdICOgb+KyGxgRAI" +
	"IMqA2hE9otG3RpR7V8bBNuSFR0eEbw3N92iRtG20YkXaaxEw800Kju2Bd7FkzjurUH+xQL1BQRCeMUTHTT0Sy87SSCsXpLY8VQEL" +
	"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"

// initGB18030Tables 惰性解压初始化GB18030解码码表与区间表
func initGB18030Tables() {
	rawCompressed, err := base64.StdEncoding.DecodeString(gb18030CompressedData)
	if err != nil {
		panic(err)
	}
	fr := flate.NewReader(bytes.NewReader(rawCompressed))
	raw, err := io.ReadAll(fr)
	_ = fr.Close()
	if err != nil {
		panic(err)
	}
	rangeCount := int(binary.LittleEndian.Uint16(raw[0:2]))
	hi := raw[2 : 2+gb18030TableSize]
	lo := raw[2+gb18030TableSize : 2+gb18030TableSize*2]
	var prev uint16
	for i := 0; i < gb18030TableSize; i++ {
		prev += uint16(hi[i])<<8 | uint16(lo[i])
		gb18030Table[i] = prev
	}
	off := 2 + gb18030TableSize*2
	gb18030Ranges = make([][2]uint16, rangeCount)
	for i := 0; i < rangeCount; i++ {
		gb18030Ranges[i][0] = binary.LittleEndian.Uint16(raw[off : off+2])
		gb18030Ranges[i][1] = binary.LittleEndian.Uint16(raw[off+2 : off+4])
		off += 4
	}
}

// isASCII 判断字节切片是否为纯ASCII编码
// 入参: src 字节切片
// 返回: bool 是否纯ASCII
func isASCII(src []byte) bool {
	for _, b := range src {
		if b >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// decodeGB18030Rune 从指定起始位置解码单个GB18030字符
// 入参: src GB18030字节切片
// 返回: r 解码后的Unicode码点, size 消耗的字节数
func decodeGB18030Rune(src []byte) (r rune, size int) {
	c0 := src[0]
	if c0 < utf8.RuneSelf {
		return rune(c0), 1
	}
	if c0 == 0x80 {
		return '\u20ac', 1
	}
	if c0 == 0xff || len(src) < 2 {
		return utf8.RuneError, 1
	}
	c1 := src[1]
	switch {
	case c1 >= 0x40 && c1 < 0x7f:
		c1 -= 0x40
	case c1 >= 0x80 && c1 < 0xff:
		c1 -= 0x41
	case c1 >= 0x30 && c1 < 0x40:
		if len(src) < 4 {
			return utf8.RuneError, 1
		}
		c2, c3 := src[2], src[3]
		if c2 < 0x81 || c2 >= 0xff || c3 < 0x30 || c3 >= 0x3a {
			return utf8.RuneError, 1
		}
		p := ((rune(c0-0x81)*10+rune(c1-0x30))*126+rune(c2-0x81))*10 + rune(c3-0x30)
		if p < 39420 {
			i, j := 0, len(gb18030Ranges)
			for i < j {
				h := i + (j-i)/2
				if p >= rune(gb18030Ranges[h][0]) {
					i = h + 1
				} else {
					j = h
				}
			}
			rg := gb18030Ranges[i-1]
			return p + rune(rg[1]) - rune(rg[0]), 4
		}
		p -= 189000
		if p >= 0 && p < 0x100000 {
			return p + 0x10000, 4
		}
		return utf8.RuneError, 1
	default:
		return utf8.RuneError, 1
	}
	idx := int(c0-0x81)*190 + int(c1)
	if idx < gb18030TableSize {
		if u := gb18030Table[idx]; u != 0 {
			return rune(u), 2
		}
	}
	return utf8.RuneError, 2
}

// decodeGB18030 将GB18030字节切片解码为去除首尾空白的UTF-8字符串
// 入参: src GB18030编码的字节切片
// 返回: string UTF-8编码的字符串
func decodeGB18030(src []byte) string {
	if len(src) == 0 {
		return ""
	}
	if isASCII(src) {
		return string(bytes.TrimSpace(src))
	}
	gb18030Once.Do(initGB18030Tables)
	var stackBuf [256]byte
	dst := stackBuf[:0]
	for i := 0; i < len(src); {
		r, sz := decodeGB18030Rune(src[i:])
		dst = utf8.AppendRune(dst, r)
		i += sz
	}
	return string(bytes.TrimSpace(dst))
}
