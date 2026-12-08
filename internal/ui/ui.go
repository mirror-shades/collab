// Package ui holds the tiny terminal helpers used by every screen.
package ui

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

const (
	reset  = "\033[0m"
	bold   = "\033[1m"
	dim    = "\033[2m"
	red    = "\033[31m"
	green  = "\033[32m"
	yellow = "\033[33m"
	cyan   = "\033[36m"
)

var (
	reader   = bufio.NewReader(os.Stdin)
	useColor bool
)

// Init prepares the terminal and decides whether color is safe to use.
func Init() {
	initTerm()
	useColor = os.Getenv("NO_COLOR") == "" && isTerminal(os.Stdout)
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func paint(code, s string) string {
	if !useColor {
		return s
	}
	return code + s + reset
}

// Title prints a section heading.
func Title(s string) {
	fmt.Println()
	fmt.Println(paint(bold+cyan, s))
	fmt.Println(paint(dim, strings.Repeat("-", len(s))))
}

func Success(format string, a ...any) {
	fmt.Println(paint(green, "ok   "+fmt.Sprintf(format, a...)))
}

func Error(format string, a ...any) {
	fmt.Println(paint(red, "err  "+fmt.Sprintf(format, a...)))
}

func Warn(format string, a ...any) {
	fmt.Println(paint(yellow, "!    "+fmt.Sprintf(format, a...)))
}

func Info(format string, a ...any) {
	fmt.Println(fmt.Sprintf(format, a...))
}

func Dim(format string, a ...any) {
	fmt.Println(paint(dim, fmt.Sprintf(format, a...)))
}

// Prompt asks for a line of text; an empty answer returns def.
func Prompt(label, def string) string {
	if def != "" {
		fmt.Printf("%s [%s]: ", label, def)
	} else {
		fmt.Printf("%s: ", label)
	}
	line, _ := reader.ReadString('\n')
	line = strings.TrimSpace(line)
	if line == "" {
		return def
	}
	return line
}

// Confirm asks a yes/no question.
func Confirm(label string, def bool) bool {
	d := "y"
	if !def {
		d = "n"
	}
	for {
		switch strings.ToLower(Prompt(label+" (y/n)", d)) {
		case "y", "yes":
			return true
		case "n", "no":
			return false
		}
	}
}

// Choose shows a numbered list and returns the 0-based pick.
func Choose(label string, options []string, def int) int {
	fmt.Println(label + ":")
	for i, o := range options {
		fmt.Printf("  %d) %s\n", i+1, o)
	}
	s := Prompt("Choose", strconv.Itoa(def+1))
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > len(options) {
		return def
	}
	return n - 1
}
