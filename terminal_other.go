//go:build !windows && !darwin

package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// terminals are the emulators tried, in order, with the arguments that come
// before the program each one should run.
var terminals = []struct {
	name string
	args []string
}{
	{"x-terminal-emulator", []string{"-e"}}, // Debian and Ubuntu's chosen one
	{"gnome-terminal", []string{"--"}},
	{"ptyxis", []string{"--"}},
	{"kgx", []string{"--"}},
	{"konsole", []string{"-e"}},
	{"xfce4-terminal", []string{"-x"}},
	{"mate-terminal", []string{"-x"}},
	{"tilix", []string{"-e"}},
	{"kitty", nil},
	{"alacritty", []string{"-e"}},
	{"wezterm", []string{"start", "--"}},
	{"foot", nil},
	{"xterm", []string{"-e"}},
}

// openTerminal opens a new terminal window in dir running command (POSIX
// shell syntax, so it may use && and quotes), and leaves it open afterwards.
// $TERMINAL wins when set; otherwise the first emulator found is used.
func openTerminal(dir, command string, env []string) error {
	script, err := terminalScript(dir, command, env, ".sh")
	if err != nil {
		return err
	}

	var argv []string
	if t := strings.TrimSpace(os.Getenv("TERMINAL")); t != "" {
		if p, err := exec.LookPath(t); err == nil {
			argv = []string{p, "-e", script}
		}
	}
	for _, t := range terminals {
		if argv != nil {
			break
		}
		if p, err := exec.LookPath(t.name); err == nil {
			argv = append(append([]string{p}, t.args...), script)
		}
	}
	if argv == nil {
		os.Remove(script)
		return fmt.Errorf("no terminal program found: install one (such as xterm) or set $TERMINAL")
	}

	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = env
	if err := cmd.Start(); err != nil {
		os.Remove(script)
		return err
	}
	go cmd.Wait()
	return nil
}
