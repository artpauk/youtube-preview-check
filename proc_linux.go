//go:build linux

package main

import (
	"os"
	"strings"
)

// runningTunnels ищет nfqws2/zapret по /proc: на роутере и в Linux-системе это
// те же демоны обхода, что winws2 на Windows. Чтение чужого /proc без прав
// администратора может не получиться — это не ошибка, просто «неизвестно».
func runningTunnels() ([]string, bool) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, false
	}
	var found []string
	known := false
	for _, e := range entries {
		if !e.IsDir() || !isDigits(e.Name()) {
			continue
		}
		data, err := os.ReadFile("/proc/" + e.Name() + "/comm")
		if err != nil {
			continue
		}
		known = true // /proc читается, значит ответ достоверный
		name := strings.TrimSpace(string(data))
		if strings.Contains(name, "nfqws") || strings.Contains(name, "zapret") {
			if !containsString(found, name) {
				found = append(found, name)
			}
		}
	}
	return found, known
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}
