//go:build ignore

// Builds collab: dist/collab.exe, one file you double-click.
//
//	go run build.go             build it
//	go run build.go -shortcut   build it and put a shortcut on your desktop
//
// Invite codes are redeemed on the studio server named in app.go
// (StudioServer); set COLLAB_SERVER=https://... to build for another one.
//
// Plain `go build` can't: Wails needs its build tags (without them the exe
// only shows an error), Windows needs -H windowsgui (or a console window
// opens behind the app), and the Svelte window has to be built first.
//
// Needs Go and Node.js. windres (MinGW) is only needed after changing the
// icon or build/app.rc; otherwise the committed .syso is used.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func main() {
	shortcut := flag.Bool("shortcut", false, "put a shortcut to the app on your desktop (Windows)")
	flag.Parse()

	root, err := os.Getwd()
	check(err)
	if _, err := os.Stat(filepath.Join(root, "frontend")); err != nil {
		fail("run this from the collab folder: go run build.go")
	}

	frontend := filepath.Join(root, "frontend")
	if _, err := os.Stat(filepath.Join(frontend, "node_modules")); err != nil {
		step("installing the window's packages")
		run(frontend, "npm", "install")
	}
	step("building the window")
	run(frontend, "npm", "run", "build")

	if runtime.GOOS == "windows" {
		resources(root)
	}

	exe := filepath.Join(root, "dist", "collab")
	ldflags := "-s -w"
	if server := os.Getenv("COLLAB_SERVER"); server != "" {
		// the server invite codes are redeemed on (default: the one in app.go)
		ldflags += " -X main.StudioServer=" + server
	}
	if runtime.GOOS == "windows" {
		exe += ".exe"
		ldflags += " -H windowsgui" // no console window behind the app
	}
	check(os.MkdirAll(filepath.Dir(exe), 0o755))
	step("building the app")
	// desktop,production: Wails' release mode
	run(root, "go", "build", "-tags", "desktop,production", "-trimpath", "-ldflags", ldflags, "-o", exe, ".")
	fmt.Println("Built", exe)

	if *shortcut {
		if runtime.GOOS != "windows" {
			fail("-shortcut only works on Windows")
		}
		desk := desktopDir()
		lnk := filepath.Join(desk, "collab.lnk")
		q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
		run(root, "powershell", "-NoProfile", "-NonInteractive", "-Command",
			"$s = (New-Object -ComObject WScript.Shell).CreateShortcut("+q(lnk)+");"+
				"$s.TargetPath = "+q(exe)+";"+
				"$s.WorkingDirectory = "+q(filepath.Dir(exe))+";"+
				"$s.IconLocation = "+q(exe+",0")+";"+
				"$s.Description = 'Make games together';"+
				"$s.Save()")
		fmt.Println("Shortcut added to", desk)
	}
}

// resources recompiles the icon, manifest and version info into the .syso
// Go links into the exe, when build/ has changed and windres is available.
func resources(root string) {
	syso := filepath.Join(root, "rsrc_windows_amd64.syso")
	if _, err := exec.LookPath("windres"); err != nil {
		return // keep the committed one
	}
	built, err := os.Stat(syso)
	stale := err != nil
	if !stale {
		entries, _ := os.ReadDir(filepath.Join(root, "build"))
		for _, e := range entries {
			if info, err := e.Info(); err == nil && !e.IsDir() && info.ModTime().After(built.ModTime()) {
				stale = true
			}
		}
	}
	if stale {
		step("updating the icon")
		run(filepath.Join(root, "build"), "windres", "-O", "coff", "-F", "pe-x86-64", "-i", "app.rc", "-o", syso)
	}
}

// desktopDir finds the desktop folder, OneDrive's included.
func desktopDir() string {
	out, err := exec.Command("powershell", "-NoProfile", "-Command", "[Environment]::GetFolderPath('Desktop')").Output()
	check(err)
	return strings.TrimSpace(string(out))
}

func step(s string) { fmt.Println("==>", s) }

func run(dir, name string, args ...string) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		fail(fmt.Sprintf("%s %s: %v", name, strings.Join(args, " "), err))
	}
}

func check(err error) {
	if err != nil {
		fail(err.Error())
	}
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, "build failed:", msg)
	os.Exit(1)
}
