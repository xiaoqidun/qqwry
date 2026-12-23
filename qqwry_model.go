package qqwry

import "strings"

// Location IP位置信息
// 字段: Country 国家, Province 省份, City 城市, District 区县, ISP 运营商, IP IP地址
type Location struct {
	Country  string // 国家
	Province string // 省份
	City     string // 城市
	District string // 区县
	ISP      string // 运营商
	IP       string // IP地址
}

// Clone 克隆Location对象
// 返回: newLocation 克隆后的对象
func (l *Location) Clone() *Location {
	if l == nil {
		return nil
	}
	clone := *l
	return &clone
}

// splitLocation 按纯真社区版IP库地理位置格式拆分结果并返回Location值
// 入参: addr 地址信息, isp 运营商信息, ip IP地址
// 返回: Location 位置信息
func splitLocation(addr string, isp string, ip string) Location {
	loc := Location{ISP: isp, IP: ip}
	const sep = "–"
	var rest string
	var found bool
	loc.Country, rest, found = strings.Cut(addr, sep)
	if found {
		loc.Province, rest, found = strings.Cut(rest, sep)
	}
	if found {
		loc.City, rest, found = strings.Cut(rest, sep)
	}
	if found {
		loc.District, _, _ = strings.Cut(rest, sep)
	}
	if loc.Country == "局域网" {
		loc.ISP = loc.Country
	}
	return loc
}

// SplitResult 按照调整后的纯真社区版IP库地理位置格式返回结果
// 入参: addr 地址信息, isp 运营商信息, ipv4 IP地址
// 返回: location 位置信息
func SplitResult(addr string, isp string, ipv4 string) (location *Location) {
	loc := splitLocation(addr, isp, ipv4)
	return &loc
}
