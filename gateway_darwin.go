//go:build darwin

package main

import (
	"os/exec"
	"strings"
)

// detectGateway спрашивает маршрут по умолчанию у route. Вывод стабильный и
// нелокализуемый в интересующей нас строке "gateway:".
func detectGateway() string {
	out, err := exec.Command("route", "-n", "get", "default").Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		if gw, ok := strings.CutPrefix(strings.TrimSpace(line), "gateway:"); ok {
			return strings.TrimSpace(gw)
		}
	}
	return ""
}
