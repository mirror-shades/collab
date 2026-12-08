package game

import (
	"os/exec"
	"syscall"
)

const createNoWindow = 0x08000000

var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	getConsoleWindow = kernel32.NewProc("GetConsoleWindow")
)

// noConsole reports whether this process has no console of its own, as in
// the desktop window. Console programs it starts would then each flash a new
// console window.
func noConsole() bool {
	h, _, _ := getConsoleWindow.Call()
	return h == 0
}

// Quiet keeps a console program from opening a window when started from the
// desktop app. From a terminal it changes nothing, so output still shows.
func Quiet(cmd *exec.Cmd) *exec.Cmd {
	if !noConsole() {
		return cmd
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= createNoWindow
	return cmd
}
