//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

func desktopAdministrator() bool {
	result, _, _ := syscall.NewLazyDLL("shell32.dll").NewProc("IsUserAnAdmin").Call()
	return result != 0
}

var (
	kernel32Console    = syscall.NewLazyDLL("kernel32.dll")
	procGetStdHandle   = kernel32Console.NewProc("GetStdHandle")
	procGetConsoleMode = kernel32Console.NewProc("GetConsoleMode")
	procSetConsoleMode = kernel32Console.NewProc("SetConsoleMode")
)

// enableANSIColor turns on virtual terminal processing for the current console
// so ANSI SGR colors render instead of appearing as escape text.
func enableANSIColor() bool {
	const stdOutputHandle = ^uintptr(11) // -11
	const enableVirtualTerminalProcessing = 0x0004
	handle, _, _ := procGetStdHandle.Call(stdOutputHandle)
	if handle == 0 || handle == ^uintptr(0) {
		return false
	}
	var mode uint32
	if ok, _, _ := procGetConsoleMode.Call(handle, uintptr(unsafe.Pointer(&mode))); ok == 0 {
		return false
	}
	if ok, _, _ := procSetConsoleMode.Call(handle, uintptr(mode|enableVirtualTerminalProcessing)); ok == 0 {
		return false
	}
	return true
}
