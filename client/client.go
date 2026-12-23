package main

import (
	"fmt"
	"os"

	"github.com/xiaoqidun/qqwry"
	"github.com/xiaoqidun/qqwry/assets"
)

var client *qqwry.Client

func init() {
	var err error
	client, err = qqwry.OpenBytes(assets.QQWryIpdb, qqwry.WithNoCache())
	if err != nil {
		panic(err)
	}
}

func main() {
	if len(os.Args) < 2 {
		return
	}
	location, err := client.Lookup(os.Args[1])
	if err != nil {
		fmt.Printf("错误：%v\n", err)
		return
	}
	emptyVal := func(val string) string {
		if val != "" {
			return val
		}
		return "未知"
	}
	fmt.Printf("国家：%s，省份：%s，城市：%s，区县：%s，运营商：%s\n",
		emptyVal(location.Country),
		emptyVal(location.Province),
		emptyVal(location.City),
		emptyVal(location.District),
		emptyVal(location.ISP),
	)
}
