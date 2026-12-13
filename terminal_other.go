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
// terminal, when set, is the terminal program (with its own arguments, such
// as "kitty -e") to use; then $TERMINAL; otherwise the first emulator found.
func openTerminal(dir, command string, env []string, terminal string) error {
	script, err := terminalScript(dir, command, env, ".sh")
	if err != nil {
		return err
	}

	var argv []string
	if t := strings.TrimSpace(terminal); t != "" {
		argv = append(terminalArgv(t), script)
	} else if t := strings.TrimSpace(os.Getenv("TERMINAL")); t != "" {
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
		return fmt.Errorf("could not open %s: %v", argv[0], err)
	}
	go cmd.Wait()
	return nil
}
