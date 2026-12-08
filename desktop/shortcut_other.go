//go:build !windows

package main

import "fmt"

func shortcutPath() (string, error) {
	return "", fmt.Errorf("desktop shortcuts are only supported on Windows for now")
}

func makeShortcut(lnk, exe string) error {
	return fmt.Errorf("desktop shortcuts are only supported on Windows for now")
}
