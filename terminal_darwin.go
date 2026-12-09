package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// openTerminal opens a new Terminal window in dir running command (POSIX
// shell syntax, so it may use && and quotes), and leaves it open afterwards.
// Terminal runs a .command file it is asked to open.
func openTerminal(dir, command string, env []string) error {
	script, err := terminalScript(dir, command, env, ".command")
	if err != nil {
		return err
	}
	if out, err := exec.Command("open", "-a", "Terminal", script).CombinedOutput(); err != nil {
		os.Remove(script)
		return fmt.Errorf("could not open Terminal: %v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
