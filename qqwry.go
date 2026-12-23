// Package qqwry 高性能、跨平台、纯 Go 语言纯真 IP 数据查询库
package qqwry

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net/netip"
	"os"
	"sync/atomic"
	"time"
)

// FormatDAT 等常量表示支持的纯真IP数据库格式标识
const (
	// FormatDAT 表示纯真DAT格式数据库
	FormatDAT = "dat"
	// FormatIPDB 表示纯真IPDB格式数据库
	FormatIPDB = "ipdb"
)

// 默认配置常量
const (
	defaultCacheCapacity = 10000
	defaultLanguage      = "CN"
	maxIPDBMetaLength    = 1 << 20
)

// 顶层导出哨兵错误
var (
	// ErrNotLoaded 表示尚未加载IP数据库
	ErrNotLoaded = errors.New("database not loaded")
	// ErrInvalidData 表示IP数据库格式无效或已损坏
	ErrInvalidData = errors.New("invalid database data")
	// ErrInvalidIP 表示传入的IP地址格式非法
	ErrInvalidIP = errors.New("invalid ip address")
	// ErrInvalidIPv4 表示传入的IP地址不是IPv4地址
	ErrInvalidIPv4 = errors.New("ip is not ipv4")
	// ErrIPNotFound 表示未在数据库中找到对应IP记录
	ErrIPNotFound = errors.New("ip not found")
	// ErrUnsupportedFormat 表示不支持的数据库格式
	ErrUnsupportedFormat = errors.New("data type not support")
	// ErrUnsupportedLanguage 表示IPDB数据库不支持请求的语言
	ErrUnsupportedLanguage = errors.New("language not support")
	// ErrUnsupportedIPv4 表示当前数据库不支持IPv4查询
	ErrUnsupportedIPv4 = errors.New("ipv4 not support")
	// ErrUnsupportedIPv6 表示当前数据库不支持IPv6查询
	ErrUnsupportedIPv6 = errors.New("ipv6 not support")
	// ErrNilArgument 表示传入的必要参数为nil
	ErrNilArgument = errors.New("nil argument")
)

var ipdbMagic = []byte(`"build"`)

// Option 配置IP查询客户端初始化参数
type Option func(*clientConfig)

// clientConfig 保存打开IP查询客户端时的内部配置项
type clientConfig struct {
	language string
	cacheCap int
}

// engine 定义DAT与IPDB具体查询引擎与顶层Client解耦的内部Interface
type engine interface {
	format() string
	buildTime() time.Time
	supportsIPv4() bool
	supportsIPv6() bool
	query(addr netip.Addr, rawIP string) (Location, error)
}

// clientState 保存不可变的引擎与缓存快照，支持原子无锁热更新
type clientState struct {
	engine engine
	cache  *Cache
}

// Client IP查询客户端，支持并发查询与无锁热更新
type Client struct {
	state    atomic.Pointer[clientState]
	language string
	cacheCap int
}

// WithCacheCapacity 配置查询结果缓存容量，小于等于0时关闭缓存
// 入参: capacity 缓存容量
// 返回: Option 客户端配置项
func WithCacheCapacity(capacity int) Option {
	return func(c *clientConfig) {
		if capacity < 0 {
			capacity = 0
		}
		c.cacheCap = capacity
	}
}

// WithNoCache 关闭查询结果缓存
// 返回: Option 客户端配置项
func WithNoCache() Option {
	return func(c *clientConfig) {
		c.cacheCap = 0
	}
}

// WithLanguage 配置IPDB数据库查询语言，默认为CN
// 入参: language 语言标识
// 返回: Option 客户端配置项
func WithLanguage(language string) Option {
	return func(c *clientConfig) {
		if language != "" {
			c.language = language
		}
	}
}

// applyOptions 汇总客户端选项为内部clientConfig结构
// 入参: opts 配置项列表
// 返回: clientConfig 汇总后的内部配置
func applyOptions(opts []Option) clientConfig {
	cfg := clientConfig{
		language: defaultLanguage,
		cacheCap: defaultCacheCapacity,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return cfg
}

// isIPDBHeader 快速判断字节切片是否具有IPDB文件头特征
// 入参: data 数据库原始字节切片
// 返回: bool 是否为IPDB格式
func isIPDBHeader(data []byte) bool {
	if len(data) < 12 {
		return false
	}
	metaLen := binary.BigEndian.Uint32(data[0:4])
	if metaLen < 2 || metaLen > maxIPDBMetaLength || uint64(4)+uint64(metaLen) > uint64(len(data)) {
		return false
	}
	meta := data[4 : 4+metaLen]
	return meta[0] == '{' && meta[len(meta)-1] == '}' && bytes.Contains(meta, ipdbMagic)
}

// DetectFormatBytes 探测字节切片对应的纯真IP数据库格式标识（dat/ipdb）
// 入参: data 数据库原始字节切片
// 返回: string 识别到的格式标识, error 探测或格式错误
func DetectFormatBytes(data []byte) (string, error) {
	if len(data) < 8 {
		return "", ErrUnsupportedFormat
	}
	if isIPDBHeader(data) {
		return FormatIPDB, nil
	}
	if isValidDATHeader(data) {
		return FormatDAT, nil
	}
	return "", ErrUnsupportedFormat
}

// buildState 根据原始数据与配置构建不可变clientState快照
// 入参: data 数据库原始字节切片, language 语言标识, cacheCap 缓存容量
// 返回: *clientState 客户端快照, error 解析错误
func buildState(data []byte, language string, cacheCap int) (*clientState, error) {
	if len(data) == 0 {
		return nil, ErrInvalidData
	}
	var eng engine
	var err error
	if isIPDBHeader(data) {
		eng, err = newIPDBEngine(data, language)
	} else {
		eng, err = newDATEngine(data)
	}
	if err != nil {
		return nil, err
	}
	var cache *Cache
	if cacheCap > 0 {
		cache = NewCache(cacheCap)
	}
	return &clientState{engine: eng, cache: cache}, nil
}

// OpenBytes 从内存字节切片打开IP查询客户端
// 入参: data DAT或IPDB数据库原始字节切片, opts 可选配置项
// 返回: *Client 客户端实例, error 打开或解析错误
func OpenBytes(data []byte, opts ...Option) (*Client, error) {
	cfg := applyOptions(opts)
	st, err := buildState(data, cfg.language, cfg.cacheCap)
	if err != nil {
		return nil, err
	}
	c := &Client{
		language: cfg.language,
		cacheCap: cfg.cacheCap,
	}
	c.state.Store(st)
	return c, nil
}

// OpenFile 从本地文件路径打开IP查询客户端
// 入参: path 本地数据库文件路径, opts 可选配置项
// 返回: *Client 客户端实例, error 读取或解析错误
func OpenFile(path string, opts ...Option) (*Client, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return OpenBytes(data, opts...)
}

// OpenReader 从顺序输入流打开IP查询客户端
// 入参: r 顺序输入流, opts 可选配置项
// 返回: *Client 客户端实例, error 读取或解析错误
func OpenReader(r io.Reader, opts ...Option) (*Client, error) {
	if r == nil {
		return nil, ErrNilArgument
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return OpenBytes(data, opts...)
}

// NewClient 创建新的IP查询客户端（向后兼容API）
// 入参: filePath 文件路径
// 返回: c 客户端实例, err 错误信息
func NewClient(filePath string) (c *Client, err error) {
	return OpenFile(filePath)
}

// NewClientFromData 从数据创建新的IP查询客户端（向后兼容API）
// 入参: body DAT数据库或IPDB数据库
// 返回: c 客户端实例, err 错误信息
func NewClientFromData(body []byte) (c *Client, err error) {
	return OpenBytes(body)
}

// loadState 原子读取当前客户端状态快照
// 返回: *clientState 状态快照
func (c *Client) loadState() *clientState {
	if c == nil {
		return nil
	}
	return c.state.Load()
}

// Format 返回当前加载的数据库格式标识（dat/ipdb）
// 返回: string 数据库格式标识
func (c *Client) Format() string {
	st := c.loadState()
	if st == nil || st.engine == nil {
		return ""
	}
	return st.engine.format()
}

// BuildTime 返回数据库构建时间（UTC），DAT格式无构建时间戳时返回零值
// 返回: time.Time 构建时间
func (c *Client) BuildTime() time.Time {
	st := c.loadState()
	if st == nil || st.engine == nil {
		return time.Time{}
	}
	return st.engine.buildTime()
}

// SupportsIPv4 返回当前加载的数据库是否支持IPv4查询
// 返回: bool 是否支持IPv4
func (c *Client) SupportsIPv4() bool {
	st := c.loadState()
	if st == nil || st.engine == nil {
		return false
	}
	return st.engine.supportsIPv4()
}

// SupportsIPv6 返回当前加载的数据库是否支持IPv6查询
// 返回: bool 是否支持IPv6
func (c *Client) SupportsIPv6() bool {
	st := c.loadState()
	if st == nil || st.engine == nil {
		return false
	}
	return st.engine.supportsIPv6()
}

// ReloadBytes 使用内存字节切片原子热更新数据库，失败时保持原有数据不变
// 入参: data 新版DAT或IPDB数据库原始字节切片
// 返回: error 加载或解析错误
func (c *Client) ReloadBytes(data []byte) error {
	if c == nil {
		return ErrNilArgument
	}
	lang := c.language
	if lang == "" {
		lang = defaultLanguage
	}
	st, err := buildState(data, lang, c.cacheCap)
	if err != nil {
		return err
	}
	c.state.Store(st)
	return nil
}

// ReloadFile 从本地文件路径原子热更新数据库，失败时保持原有数据不变
// 入参: path 新版数据库文件路径
// 返回: error 读取或解析错误
func (c *Client) ReloadFile(path string) error {
	if c == nil {
		return ErrNilArgument
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return c.ReloadBytes(data)
}

// ReloadReader 从顺序输入流原子热更新数据库，失败时保持原有数据不变
// 入参: r 顺序输入流
// 返回: error 读取或解析错误
func (c *Client) ReloadReader(r io.Reader) error {
	if c == nil || r == nil {
		return ErrNilArgument
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	return c.ReloadBytes(data)
}

// canonicalIP 返回规范化的IP字符串，与原串一致时复用原串避免分配
// 入参: addr 已Unmap的netip.Addr, rawIP 可选原始IP字符串
// 返回: string 规范化IP字符串
func canonicalIP(addr netip.Addr, rawIP string) string {
	var buf [64]byte
	keyBytes := addr.AppendTo(buf[:0])
	if len(rawIP) == len(keyBytes) && string(keyBytes) == rawIP {
		return rawIP
	}
	return string(keyBytes)
}

// queryAddr 使用规范化的netip.Addr执行缓存与引擎查询
// 入参: st 客户端状态快照, addr 已解析的netip.Addr, rawIP 可选原始IP字符串
// 返回: Location 位置信息, error 查询错误
func queryAddr(st *clientState, addr netip.Addr, rawIP string) (Location, error) {
	addr = addr.Unmap()
	var buf [64]byte
	keyBytes := addr.AppendTo(buf[:0])
	if st.cache != nil {
		if loc, ok := st.cache.getValueBytes(keyBytes); ok {
			return loc, nil
		}
	}
	canonIP := rawIP
	if len(rawIP) != len(keyBytes) || string(keyBytes) != rawIP {
		canonIP = string(keyBytes)
	}
	loc, err := st.engine.query(addr, canonIP)
	if err != nil {
		return Location{}, err
	}
	if st.cache != nil {
		st.cache.setValue(canonIP, loc)
	}
	return loc, nil
}

// Lookup 查询IP地址并返回位置信息值副本，命中缓存时零堆分配
// 入参: ip IP地址字符串
// 返回: Location 位置信息, error 查询错误
func (c *Client) Lookup(ip string) (Location, error) {
	st := c.loadState()
	if st == nil || st.engine == nil {
		return Location{}, ErrNotLoaded
	}
	if st.cache != nil {
		if loc, ok := st.cache.getValue(ip); ok {
			return loc, nil
		}
	}
	parsed, err := netip.ParseAddr(ip)
	if err != nil {
		if st.engine.format() == FormatDAT {
			return Location{}, ErrInvalidIPv4
		}
		return Location{}, ErrInvalidIP
	}
	return queryAddr(st, parsed, ip)
}

// QueryAddr 使用netip.Addr查询IP位置信息，命中缓存时零堆分配
// 入参: addr 已解析的netip.Addr地址
// 返回: Location 位置信息, error 查询错误
func (c *Client) QueryAddr(addr netip.Addr) (Location, error) {
	st := c.loadState()
	if st == nil || st.engine == nil {
		return Location{}, ErrNotLoaded
	}
	if !addr.IsValid() {
		if st.engine.format() == FormatDAT {
			return Location{}, ErrInvalidIPv4
		}
		return Location{}, ErrInvalidIP
	}
	return queryAddr(st, addr, "")
}

// QueryIP 查询IP并返回位置信息指针（向后兼容API）
// 入参: ip IP地址
// 返回: location 位置信息, err 错误信息
func (c *Client) QueryIP(ip string) (location *Location, err error) {
	loc, err := c.Lookup(ip)
	if err != nil {
		return nil, err
	}
	return &loc, nil
}

// queryIPDat 直接从DAT引擎查询IP，供包级兼容函数使用
// 入参: ipv4 IPv4地址
// 返回: location 位置信息, err 错误信息
func (c *Client) queryIPDat(ipv4 string) (location *Location, err error) {
	st := c.loadState()
	if st == nil || st.engine == nil {
		return nil, ErrNotLoaded
	}
	eng, ok := st.engine.(*datEngine)
	if !ok {
		return nil, ErrNotLoaded
	}
	parsed, err := netip.ParseAddr(ipv4)
	if err != nil {
		return nil, ErrInvalidIPv4
	}
	parsed = parsed.Unmap()
	loc, err := eng.query(parsed, canonicalIP(parsed, ipv4))
	if err != nil {
		return nil, err
	}
	return &loc, nil
}

// queryIPIpdb 直接从IPDB引擎查询IP，供包级兼容函数使用
// 入参: ip IP地址
// 返回: location 位置信息, err 错误信息
func (c *Client) queryIPIpdb(ip string) (location *Location, err error) {
	st := c.loadState()
	if st == nil || st.engine == nil {
		return nil, ErrNotLoaded
	}
	eng, ok := st.engine.(*ipdbEngine)
	if !ok {
		return nil, ErrNotLoaded
	}
	parsed, err := netip.ParseAddr(ip)
	if err != nil {
		return nil, ErrInvalidIP
	}
	parsed = parsed.Unmap()
	loc, err := eng.query(parsed, canonicalIP(parsed, ip))
	if err != nil {
		return nil, err
	}
	return &loc, nil
}
