package qqwry

import "sync/atomic"

// defaultClient 默认全局客户端实例，支持原子无锁读取与热更新
var defaultClient atomic.Pointer[Client]

// LoadData 从内存加载IP数据库到全局默认客户端（向后兼容API）
// 入参: database DAT数据库或IPDB数据库
func LoadData(database []byte) {
	c, err := OpenBytes(database)
	if err != nil {
		panic(err)
	}
	defaultClient.Store(c)
}

// LoadFile 从文件加载IP数据库到全局默认客户端（向后兼容API）
// 入参: filepath 文件路径
// 返回: err 错误信息
func LoadFile(filepath string) (err error) {
	c, err := OpenFile(filepath)
	if err != nil {
		return err
	}
	defaultClient.Store(c)
	return nil
}

// QueryIP 从全局默认客户端的内存或缓存查询IP（向后兼容API）
// 入参: ip IP地址
// 返回: location 位置信息, err 错误信息
func QueryIP(ip string) (location *Location, err error) {
	c := defaultClient.Load()
	if c == nil {
		return nil, ErrNotLoaded
	}
	return c.QueryIP(ip)
}

// QueryIPDat 从全局默认客户端的DAT数据库直接查询IP（向后兼容API）
// 入参: ipv4 IPv4地址
// 返回: location 位置信息, err 错误信息
func QueryIPDat(ipv4 string) (location *Location, err error) {
	c := defaultClient.Load()
	if c == nil {
		return nil, ErrNotLoaded
	}
	return c.queryIPDat(ipv4)
}

// QueryIPIpdb 从全局默认客户端的IPDB数据库直接查询IP（向后兼容API）
// 入参: ip IP地址
// 返回: location 位置信息, err 错误信息
func QueryIPIpdb(ip string) (location *Location, err error) {
	c := defaultClient.Load()
	if c == nil {
		return nil, ErrNotLoaded
	}
	return c.queryIPIpdb(ip)
}
