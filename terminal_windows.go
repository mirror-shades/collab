package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

const (
	createNewConsole         = 0x00000010
	createUnicodeEnvironment = 0x00000400
)

// openTerminal opens a new console window in dir running command, and
// leaves it open afterwards. The command line is handed to cmd.exe as is,
// so it may use && and quotes.
//
// It calls CreateProcess itself rather than going through os/exec: Go
// always hands a new process its standard input and output, the null
// device when none are given, so the window would open but cmd.exe would
// read and write nowhere: a blank window that ignores typing. Without
// those handles the new console's own are used.
func openTerminal(dir, command string, env []string) error {
	shell := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	if os.Getenv("SystemRoot") == "" {
		shell = "cmd.exe"
	}
	line, err := syscall.UTF16PtrFromString(`cmd.exe /k "` + command + `"`)
	if err != nil {
		return err
	}
	app, err := syscall.UTF16PtrFromString(shell)
	if err != nil {
		return err
	}
	wd, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	block := envBlock(env)

	si := &syscall.StartupInfo{}
	si.Cb = uint32(unsafe.Sizeof(*si))
	pi := &syscall.ProcessInformation{}
	err = syscall.CreateProcess(app, line, nil, nil, false,
		createNewConsole|createUnicodeEnvironment, &block[0], wd, si, pi)
	if err != nil {
		return err
	}
	syscall.CloseHandle(pi.Thread)
	syscall.CloseHandle(pi.Process)
	return nil
}

// envBlock turns KEY=value pairs into a Windows environment block. Names
// are case-insensitive there, so a later PATH replaces an earlier Path.
func envBlock(env []string) []uint16 {
	seen := map[string]int{}
	var kept []string
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if name == "" {
			kept = append(kept, kv) // "=C:=C:\..." drive entries, as they are
			continue
		}
		key := strings.ToUpper(name)
		if i, ok := seen[key]; ok {
			kept[i] = kv
			continue
		}
		seen[key] = len(kept)
		kept = append(kept, kv)
	}
	var b []uint16
	for _, kv := range kept {
		b = append(b, utf16.Encode([]rune(kv))...)
		b = append(b, 0)
	}
	return append(b, 0)
}
