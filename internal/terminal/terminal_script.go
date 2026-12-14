//go:build !windows

package terminal

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

// shellQuote quotes s for a POSIX shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// terminalScript writes a throwaway shell script that goes to dir, sets the
// entries of env that differ from this process's own environment, runs
// command and then leaves an interactive shell open, as cmd.exe /k does on
// Windows. The variables are written into the script because a terminal
// started through a launcher (macOS's open, gnome-terminal's server) does
// not inherit ours. The script deletes itself when it runs.
func terminalScript(dir, command string, env []string, suffix string) (string, error) {
	current := map[string]string{}
	for _, kv := range os.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		current[k] = v
	}
	// later entries win, as with exec.Cmd.Env
	want := map[string]string{}
	var order []string
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || !envName.MatchString(k) {
			continue
		}
		if _, seen := want[k]; !seen {
			order = append(order, k)
		}
		want[k] = v
	}

	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString(`rm -f "$0"` + "\n")
	fmt.Fprintf(&b, "cd %s || exit 1\n", shellQuote(dir))
	for _, k := range order {
		if v, ok := current[k]; ok && v == want[k] {
			continue
		}
		fmt.Fprintf(&b, "export %s=%s\n", k, shellQuote(want[k]))
	}
	b.WriteString(command + "\n")
	b.WriteString(`exec "${SHELL:-/bin/sh}" -i` + "\n")

	f, err := os.CreateTemp("", "collab-*"+suffix)
	if err != nil {
		return "", err
	}
	if _, err := f.WriteString(b.String()); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	if err := os.Chmod(f.Name(), 0o700); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}
