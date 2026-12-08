package main

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"

	"collab/internal/game"
)

// shortcutPath is collab.lnk on the person's desktop (OneDrive-aware).
func shortcutPath() (string, error) {
	desk, err := windows.KnownFolderPath(windows.FOLDERID_Desktop, 0)
	if err != nil {
		return "", fmt.Errorf("could not find the desktop: %v", err)
	}
	return filepath.Join(desk, "collab.lnk"), nil
}

// makeShortcut writes a .lnk pointing at exe, through the Windows Script Host.
func makeShortcut(lnk, exe string) error {
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	script := "$s = (New-Object -ComObject WScript.Shell).CreateShortcut(" + q(lnk) + ");" +
		"$s.TargetPath = " + q(exe) + ";" +
		"$s.WorkingDirectory = " + q(filepath.Dir(exe)) + ";" +
		"$s.IconLocation = " + q(exe+",0") + ";" +
		"$s.Description = 'Make games together';" +
		"$s.Save()"
	cmd := game.Quiet(exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script))
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("could not make the shortcut: %v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
