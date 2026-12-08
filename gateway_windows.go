//go:build windows

package main

import (
	"net"
	"os/exec"
	"strings"
)

// detectGateway ищет шлюз по умолчанию через таблицу маршрутов. Разбираем
// именно числа: `route print -4` печатается по-английски и по-русски
// по-разному, а колонка с 0.0.0.0 в обоих случаях одна и та же.
func detectGateway() string {
	out, err := exec.Command("route", "print", "-4").Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		// 0.0.0.0  0.0.0.0  192.168.1.1  192.168.1.10  25
		if len(f) >= 4 && f[0] == "0.0.0.0" && f[1] == "0.0.0.0" && net.ParseIP(f[2]) != nil {
			return f[2]
		}
	}
	return ""
}
