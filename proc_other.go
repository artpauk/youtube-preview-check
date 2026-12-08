//go:build !windows && !linux

package main

// runningTunnels на macOS и остальных системах ничего не проверяет: там нет ни
// winws2, ни /proc. Возвращаем «неизвестно», чтобы отчёт не врал про обход.
func runningTunnels() ([]string, bool) {
	return nil, false
}
