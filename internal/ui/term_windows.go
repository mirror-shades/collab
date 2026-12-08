//go:build windows

package ui

import (
	"os"
	"syscall"
	"unsafe"
)

// initTerm turns on ANSI escape handling in the Windows console.
func initTerm() {
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	getMode := kernel32.NewProc("GetConsoleMode")
	setMode := kernel32.NewProc("SetConsoleMode")

	h := os.Stdout.Fd()
	var mode uint32
	if r, _, _ := getMode.Call(h, uintptr(unsafe.Pointer(&mode))); r == 0 {
		return
	}
	const enableVirtualTerminalProcessing = 0x0004
	setMode.Call(h, uintptr(mode|enableVirtualTerminalProcessing))
}
