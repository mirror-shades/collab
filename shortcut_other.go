//go:build !windows && !darwin

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// shortcutPath is collab.desktop in the person's desktop folder, as
// xdg-user-dir names it (~/Desktop otherwise).
func shortcutPath() (string, error) {
	var desk string
	if out, err := exec.Command("xdg-user-dir", "DESKTOP").Output(); err == nil {
		desk = strings.TrimSpace(string(out))
	}
	if desk == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		desk = filepath.Join(home, "Desktop")
	}
	if info, err := os.Stat(desk); err != nil || !info.IsDir() {
		return "", fmt.Errorf("could not find the desktop folder %s", desk)
	}
	return filepath.Join(desk, "collab.desktop"), nil
}

// desktopQuote quotes an Exec argument as the Desktop Entry spec asks.
func desktopQuote(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", `$`, `\$`)
	return `"` + r.Replace(s) + `"`
}

// makeShortcut writes a launcher for exe. File managers only run desktop
// files that are executable; GNOME also wants them marked trusted.
func makeShortcut(path, exe string) error {
	entry := "[Desktop Entry]\n" +
		"Type=Application\n" +
		"Name=collab\n" +
		"Comment=Make games together\n" +
		"Exec=" + strings.ReplaceAll(desktopQuote(exe), "%", "%%") + "\n" +
		"Path=" + filepath.Dir(exe) + "\n" +
		"Terminal=false\n"
	if err := os.WriteFile(path, []byte(entry), 0o755); err != nil {
		return fmt.Errorf("could not make the shortcut: %v", err)
	}
	if err := os.Chmod(path, 0o755); err != nil {
		return err
	}
	if p, err := exec.LookPath("gio"); err == nil {
		_ = exec.Command(p, "set", path, "metadata::trusted", "true").Run()
	}
	return nil
}
