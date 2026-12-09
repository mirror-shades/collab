package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// appBundle is the .app this program runs from, if any.
func appBundle() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return "", err
	}
	// .../collab.app/Contents/MacOS/collab
	bundle := filepath.Dir(filepath.Dir(filepath.Dir(exe)))
	if !strings.HasSuffix(bundle, ".app") {
		return "", fmt.Errorf("collab is not running from an app bundle")
	}
	return bundle, nil
}

// shortcutPath is collab.app on the desktop. Only offered when collab runs
// from an app bundle: a link to a bare program would open in Terminal.
func shortcutPath() (string, error) {
	if _, err := appBundle(); err != nil {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	desk := filepath.Join(home, "Desktop")
	if _, err := os.Stat(desk); err != nil {
		return "", fmt.Errorf("could not find the desktop: %v", err)
	}
	return filepath.Join(desk, "collab.app"), nil
}

// makeShortcut links the app bundle onto the desktop. exe is ignored: the
// link points at the bundle around it.
func makeShortcut(link, exe string) error {
	bundle, err := appBundle()
	if err != nil {
		return err
	}
	if err := os.Symlink(bundle, link); err != nil {
		return fmt.Errorf("could not make the shortcut: %v", err)
	}
	return nil
}
