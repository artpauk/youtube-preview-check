//go:build windows

package main

import "syscall"

// enableUTF8Console переключает кодовую страницу консоли на UTF-8: иначе в
// старом cmd.exe русский текст выведется кракозябрами. Ошибки намеренно
// игнорируются — при перенаправлении вывода консоли может не быть вовсе.
func enableUTF8Console() {
	k := syscall.NewLazyDLL("kernel32.dll")
	k.NewProc("SetConsoleOutputCP").Call(65001)
	k.NewProc("SetConsoleCP").Call(65001)
}
