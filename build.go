//go:build ignore

// Builds collab: one thing you double-click, dist/collab.exe on Windows,
// dist/collab.app on macOS and dist/collab on Linux.
//
//	go run build.go             build it
//	go run build.go -shortcut   build it and put a shortcut on your desktop
//
// Invite codes are redeemed on the studio server named in app.go
// (StudioServer); set COLLAB_SERVER=https://... to build for another one.
// Set COLLAB_VERSION=v0.3.0 to stamp a release's version (the release
// workflow does); unstamped builds are "dev" and never update themselves.
//
// Plain `go build` can't: Wails needs its build tags (without them the exe
// only shows an error), Windows needs -H windowsgui (or a console window
// opens behind the app), macOS needs an app bundle, and the Svelte window
// has to be built first. Build on the system you build for: the window
// needs cgo on macOS and Linux (with WebKitGTK's dev package there).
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
	shortcut := flag.Bool("shortcut", false, "put a shortcut to the app on your desktop")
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
		ldflags += " -X collab/internal/app.StudioServer=" + server
	}
	if v := os.Getenv("COLLAB_VERSION"); v != "" {
		// a release's tag (v0.3.0): the app updates itself from newer
		// releases. Without it the app is "dev" and never does.
		ldflags += " -X collab/internal/app.Version=" + v
	}
	tags := "desktop,production" // Wails' release mode
	var env []string
	switch runtime.GOOS {
	case "windows":
		exe += ".exe"
		ldflags += " -H windowsgui" // no console window behind the app
	case "darwin":
		// Finder only opens a bundle as an app; a bare program opens Terminal
		exe = filepath.Join(root, "dist", "collab.app", "Contents", "MacOS", "collab")
		// what Wails' own build links for its file dialogs
		env = append(env, "CGO_LDFLAGS="+strings.TrimSpace(os.Getenv("CGO_LDFLAGS")+" -framework UniformTypeIdentifiers"))
	case "linux":
		// newer distributions (Ubuntu 24.04 on) only ship WebKitGTK 4.1
		if exec.Command("pkg-config", "--exists", "webkit2gtk-4.0").Run() != nil &&
			exec.Command("pkg-config", "--exists", "webkit2gtk-4.1").Run() == nil {
			tags += ",webkit2_41"
		}
	}
	check(os.MkdirAll(filepath.Dir(exe), 0o755))
	step("building the app")
	runEnv(root, env, "go", "build", "-tags", tags, "-trimpath", "-ldflags", ldflags, "-o", exe, ".")
	target := exe // what is double-clicked
	if runtime.GOOS == "darwin" {
		target = filepath.Join(root, "dist", "collab.app")
		bundle(root, target)
	}
	fmt.Println("Built", target)

	if *shortcut {
		addShortcut(target)
	}
}

// version is the app's version: COLLAB_VERSION without its v, or else the
// one kept in build/app.rc.
func version(root string) string {
	if v := os.Getenv("COLLAB_VERSION"); v != "" {
		return strings.TrimPrefix(v, "v")
	}
	b, err := os.ReadFile(filepath.Join(root, "build", "app.rc"))
	if err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if _, rest, ok := strings.Cut(line, `"ProductVersion", "`); ok {
				if v, _, ok := strings.Cut(rest, `"`); ok {
					return v
				}
			}
		}
	}
	return "0.0.0"
}

// bundle finishes collab.app around the program just built: Info.plist, the
// icon (made from build/appicon.png with sips and iconutil, which come with
// macOS) and an ad-hoc signature, which Apple silicon needs to run it.
func bundle(root, app string) {
	step("making collab.app")
	contents := filepath.Join(app, "Contents")
	res := filepath.Join(contents, "Resources")
	check(os.MkdirAll(res, 0o755))

	v := version(root)
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleName</key><string>collab</string>
	<key>CFBundleDisplayName</key><string>collab</string>
	<key>CFBundleIdentifier</key><string>app.collab.desktop</string>
	<key>CFBundleExecutable</key><string>collab</string>
	<key>CFBundleIconFile</key><string>collab</string>
	<key>CFBundlePackageType</key><string>APPL</string>
	<key>CFBundleShortVersionString</key><string>` + v + `</string>
	<key>CFBundleVersion</key><string>` + v + `</string>
	<key>LSMinimumSystemVersion</key><string>10.15</string>
	<key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
`
	check(os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(plist), 0o644))

	icns := filepath.Join(res, "collab.icns")
	if err := makeIcns(filepath.Join(root, "build", "appicon.png"), icns); err != nil {
		fmt.Println("    (no icon:", err, ")")
	}
	if out, err := exec.Command("codesign", "--force", "--deep", "--sign", "-", app).CombinedOutput(); err != nil {
		fmt.Println("    (not signed:", strings.TrimSpace(string(out)), ")")
	}
}

// makeIcns turns a square PNG into a macOS icon file.
func makeIcns(png, icns string) error {
	set, err := os.MkdirTemp("", "collab-*.iconset")
	if err != nil {
		return err
	}
	defer os.RemoveAll(set)
	for _, size := range []int{16, 32, 128, 256, 512} {
		for _, scale := range []int{1, 2} {
			name := fmt.Sprintf("icon_%dx%d.png", size, size)
			if scale == 2 {
				name = fmt.Sprintf("icon_%dx%d@2x.png", size, size)
			}
			px := fmt.Sprint(size * scale)
			if out, err := exec.Command("sips", "-z", px, px, png, "--out", filepath.Join(set, name)).CombinedOutput(); err != nil {
				return fmt.Errorf("sips: %v %s", err, strings.TrimSpace(string(out)))
			}
		}
	}
	if out, err := exec.Command("iconutil", "-c", "icns", set, "-o", icns).CombinedOutput(); err != nil {
		return fmt.Errorf("iconutil: %v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// addShortcut puts a shortcut to target on the desktop: a .lnk on Windows,
// a link to collab.app on macOS, a .desktop launcher on Linux.
func addShortcut(target string) {
	desk := desktopDir()
	switch runtime.GOOS {
	case "windows":
		lnk := filepath.Join(desk, "collab.lnk")
		q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
		run(filepath.Dir(target), "powershell", "-NoProfile", "-NonInteractive", "-Command",
			"$s = (New-Object -ComObject WScript.Shell).CreateShortcut("+q(lnk)+");"+
				"$s.TargetPath = "+q(target)+";"+
				"$s.WorkingDirectory = "+q(filepath.Dir(target))+";"+
				"$s.IconLocation = "+q(target+",0")+";"+
				"$s.Description = 'Make games together';"+
				"$s.Save()")
	case "darwin":
		link := filepath.Join(desk, "collab.app")
		if cur, err := os.Readlink(link); err == nil && cur != target {
			os.Remove(link) // an older build somewhere else
		}
		if _, err := os.Lstat(link); err != nil {
			check(os.Symlink(target, link))
		}
	default:
		r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", `$`, `\$`, "%", "%%")
		entry := "[Desktop Entry]\nType=Application\nName=collab\nComment=Make games together\n" +
			"Exec=\"" + r.Replace(target) + "\"\nPath=" + filepath.Dir(target) + "\nTerminal=false\n"
		file := filepath.Join(desk, "collab.desktop")
		check(os.WriteFile(file, []byte(entry), 0o755))
		check(os.Chmod(file, 0o755))
		if p, err := exec.LookPath("gio"); err == nil {
			_ = exec.Command(p, "set", file, "metadata::trusted", "true").Run()
		}
	}
	fmt.Println("Shortcut added to", desk)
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

// desktopDir finds the desktop folder: OneDrive's on Windows, the one
// xdg-user-dir names on Linux.
func desktopDir() string {
	switch runtime.GOOS {
	case "windows":
		out, err := exec.Command("powershell", "-NoProfile", "-Command", "[Environment]::GetFolderPath('Desktop')").Output()
		check(err)
		return strings.TrimSpace(string(out))
	case "linux":
		if out, err := exec.Command("xdg-user-dir", "DESKTOP").Output(); err == nil {
			if d := strings.TrimSpace(string(out)); d != "" {
				return d
			}
		}
	}
	home, err := os.UserHomeDir()
	check(err)
	return filepath.Join(home, "Desktop")
}

func step(s string) { fmt.Println("==>", s) }

func run(dir, name string, args ...string) { runEnv(dir, nil, name, args...) }

// runEnv runs a command with extra KEY=value environment entries.
func runEnv(dir string, env []string, name string, args ...string) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	if env != nil {
		cmd.Env = append(os.Environ(), env...)
	}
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
