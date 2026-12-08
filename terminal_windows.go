package main

import (
	"os/exec"
	"syscall"
)

const createNewConsole = 0x00000010

// openTerminal opens a new console window in dir running command, and
// leaves it open afterwards. The command line is handed to cmd.exe as is,
// so it may use && and quotes.
func openTerminal(dir, command string, env []string) error {
	cmd := exec.Command("cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine:       `cmd.exe /k "` + command + `"`,
		CreationFlags: createNewConsole,
	}
	cmd.Dir = dir
	cmd.Env = env
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
