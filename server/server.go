package main

import (
	"encoding/json"
	"flag"
	"net"
	"net/http"
	"strings"

	"github.com/xiaoqidun/qqwry"
	"github.com/xiaoqidun/qqwry/assets"
)

type resp struct {
	Data    *qqwry.Location `json:"data"`
	Success bool            `json:"success"`
	Message string          `json:"message"`
}

func init() {
	qqwry.LoadData(assets.QQWryIpdb)
}

func main() {
	listen := flag.String("listen", "127.0.0.1:80", "http server listen addr")
	flag.Parse()
	http.HandleFunc("/ip/", IpAPI)
	if err := http.ListenAndServe(*listen, nil); err != nil {
		panic(err)
	}
}

func IpAPI(writer http.ResponseWriter, request *http.Request) {
	ip := strings.TrimPrefix(request.URL.Path, "/ip/")
	if ip == "" {
		if host, _, err := net.SplitHostPort(request.RemoteAddr); err == nil {
			ip = host
		} else {
			ip = request.RemoteAddr
		}
	}
	response := &resp{}
	location, err := qqwry.QueryIP(ip)
	if err != nil {
		response.Message = err.Error()
	} else {
		response.Data = location
		response.Success = true
	}
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	b, _ := json.MarshalIndent(response, "", "  ")
	_, _ = writer.Write(b)
}
