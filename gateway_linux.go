//go:build linux

package main

import (
	"net"
	"os"
	"strconv"
	"strings"
)

// detectGateway берёт шлюз из /proc/net/route: строка с Destination 00000000 —
// это маршрут по умолчанию. Gateway там записан шестнадцатеричным числом в
// порядке байтов хоста, поэтому переставляем байты.
func detectGateway() string {
	data, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || f[1] != "00000000" {
			continue
		}
		v, err := strconv.ParseUint(f[2], 16, 32)
		if err != nil || v == 0 {
			continue
		}
		ip := net.IPv4(byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
		return ip.String()
	}
	return ""
}
