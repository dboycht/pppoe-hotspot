package main

import (
	"errors"
	"path/filepath"
	"syscall"
	"unsafe"
)

func systemProc(dll, name string) (*syscall.LazyProc, error) {
	directory := syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemDirectoryW")
	buffer := make([]uint16, 32768)
	length, _, _ := directory.Call(uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)))
	if length == 0 || length >= uintptr(len(buffer)) {
		return nil, errors.New("the system directory is unavailable")
	}
	path := filepath.Join(syscall.UTF16ToString(buffer[:length]), dll)
	proc := syscall.NewLazyDLL(path).NewProc(name)
	return proc, proc.Find()
}

func openBrowser(address string) error {
	open, err := systemProc("shell32.dll", "ShellExecuteW")
	if err != nil {
		return err
	}
	action, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	target, err := syscall.UTF16PtrFromString(address)
	if err != nil {
		return err
	}
	result, _, _ := open.Call(0, uintptr(unsafe.Pointer(action)), uintptr(unsafe.Pointer(target)), 0, 0, 1)
	if result <= 32 {
		return errors.New("the default browser could not be launched")
	}
	return nil
}

func showMessage(message string) {
	box, err := systemProc("user32.dll", "MessageBoxW")
	if err != nil {
		return
	}
	text, err := syscall.UTF16PtrFromString(message)
	if err != nil {
		return
	}
	title, err := syscall.UTF16PtrFromString("PPPoE Hotspot")
	if err != nil {
		return
	}
	box.Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), 0x40)
}
