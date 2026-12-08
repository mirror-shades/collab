//go:build !windows

package main

import "fmt"

func openTerminal(dir, command string, env []string) error {
	return fmt.Errorf("opening a terminal is only supported on Windows for now")
}
