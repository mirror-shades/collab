package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// openTerminal opens a new Terminal window in dir running command (POSIX
// shell syntax, so it may use && and quotes), and leaves it open afterwards.
// Terminal runs a .command file it is asked to open. terminal, when set, is
// the terminal program (with its own arguments, such as "open -a iTerm" or
// "alacritty -e") to use instead.
func openTerminal(dir, command string, env []string, terminal string) error {
	script, err := terminalScript(dir, command, env, ".command")
	if err != nil {
		return err
	}
	if t := strings.TrimSpace(terminal); t != "" {
		argv := append(terminalArgv(t), script)
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Dir = dir
		cmd.Env = env
		if err := cmd.Start(); err != nil {
			os.Remove(script)
			return fmt.Errorf("could not open %s: %v", t, err)
		}
		go cmd.Wait() // it runs until the person closes the window
		return nil
	}
	if out, err := exec.Command("open", "-a", "Terminal", script).CombinedOutput(); err != nil {
		os.Remove(script)
		return fmt.Errorf("could not open Terminal: %v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
