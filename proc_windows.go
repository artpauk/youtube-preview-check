//go:build windows

package main

import (
	"strings"
	"syscall"
	"unsafe"
)

// processEntry32 — PROCESSENTRY32W из tlhelp32.h, нужен только для чтения имён.
type processEntry32 struct {
	Size            uint32
	CntUsage        uint32
	ProcessID       uint32
	DefaultHeapID   uintptr
	ModuleID        uint32
	CntThreads      uint32
	ParentProcessID uint32
	PriClassBase    int32
	Flags           uint32
	ExeFile         [260]uint16
}

const th32csSnapProcess = 0x00000002

var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	procCreateSnap   = kernel32.NewProc("CreateToolhelp32Snapshot")
	procProcessFirst = kernel32.NewProc("Process32FirstW")
	procProcessNext  = kernel32.NewProc("Process32NextW")
	procCloseHandle  = kernel32.NewProc("CloseHandle")
)

// runningTunnels ищет winws2/winws от zapret через снимок процессов.
//
// Читаем WinAPI напрямую, а не через tasklist: внешний процесс может быть
// запрещён политикой, а снимок не требует ни прав администратора, ни запуска
// чего-либо, и видит процессы чужих пользователей.
//
// Второй результат — «удалось ли вообще посмотреть». Если нет, отчёт честно
// скажет «неизвестно», а не «обход не запущен».
func runningTunnels() ([]string, bool) {
	snap, _, _ := procCreateSnap.Call(th32csSnapProcess, 0)
	if snap == 0 || snap == uintptr(syscall.InvalidHandle) {
		return nil, false
	}
	defer procCloseHandle.Call(snap)

	var entry processEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	ok, _, _ := procProcessFirst.Call(snap, uintptr(unsafe.Pointer(&entry)))
	if ok == 0 {
		return nil, false
	}

	var found []string
	for ok != 0 {
		name := strings.ToLower(syscall.UTF16ToString(entry.ExeFile[:]))
		if strings.Contains(name, "winws") || strings.Contains(name, "zapret") {
			if !containsString(found, name) {
				found = append(found, name)
			}
		}
		entry.Size = uint32(unsafe.Sizeof(entry))
		ok, _, _ = procProcessNext.Call(snap, uintptr(unsafe.Pointer(&entry)))
	}
	return found, true
}
