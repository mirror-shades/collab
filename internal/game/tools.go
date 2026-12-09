package game

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"collab/internal/config"
)

// Tool is an AI coding assistant the launcher knows how to start and install.
type Tool struct {
	ID      string `json:"id"`      // stored in config.Harness
	Name    string `json:"name"`    // shown to people
	Command string `json:"command"` // what to run in the game folder
	Install string `json:"install"` // shell command that installs it (cmd.exe syntax on Windows)
	Needs   string `json:"needs"`   // a program the installer needs, if any
}

// Tools lists the assistants offered in setup. All three read the game's
// AGENTS.md (Claude Code through CLAUDE.md, which points at it).
func Tools() []Tool {
	claudeInstall := "curl -fsSL https://claude.ai/install.sh | bash"
	if runtime.GOOS == "windows" {
		claudeInstall = `powershell -NoProfile -ExecutionPolicy Bypass -Command "irm https://claude.ai/install.ps1 | iex"`
	}
	// OpenCode ships one standalone program, so it needs no Node.js. Its
	// script puts it in ~/.opencode/bin; on Windows (no script there) the
	// same zip is unpacked into that folder.
	opencodeInstall := "curl -fsSL https://opencode.ai/v2/install | bash"
	if runtime.GOOS == "windows" {
		opencodeInstall = `powershell -NoProfile -ExecutionPolicy Bypass -Command "` +
			`$ErrorActionPreference='Stop'; $ProgressPreference='SilentlyContinue'; ` +
			`[Net.ServicePointManager]::SecurityProtocol=[Net.SecurityProtocolType]::Tls12; ` +
			`$a='x64'; if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { $a='arm64' }; ` +
			`$d=Join-Path $HOME '.opencode\bin'; New-Item -ItemType Directory -Force $d | Out-Null; ` +
			`$z=Join-Path $env:TEMP 'opencode.zip'; $x=Join-Path $env:TEMP 'opencode-unzip'; ` +
			`Write-Host 'Downloading OpenCode...'; ` +
			`Invoke-WebRequest ('https://opencode.ai/update/api/latest/cli/opencode/opencode-windows-' + $a + '.zip') -OutFile $z; ` +
			`if (Test-Path $x) { Remove-Item -Recurse -Force $x }; Expand-Archive $z $x -Force; ` +
			`$e=Get-ChildItem $x -Recurse -Filter opencode.exe | Select-Object -First 1; ` +
			`if (-not $e) { throw 'opencode.exe was not in the download' }; ` +
			`Copy-Item $e.FullName $d -Force; Remove-Item -Recurse -Force $x, $z"`
	}
	return []Tool{
		{ID: "claude", Name: "Claude Code", Command: "claude", Install: claudeInstall},
		{ID: "gpt", Name: "Codex", Command: "codex", Install: "npm install -g @openai/codex", Needs: "npm"},
		{ID: "opencode", Name: "OpenCode", Command: "opencode", Install: opencodeInstall},
	}
}

// ToolByID returns the known tool with that id, if any.
func ToolByID(id string) (Tool, bool) {
	for _, t := range Tools() {
		if t.ID == id {
			return t, true
		}
	}
	return Tool{}, false
}

// ToolName is the friendly name for the configured assistant.
func ToolName(cfg *config.Config) string {
	if t, ok := ToolByID(cfg.Harness); ok {
		return t.Name
	}
	return ""
}

// InstallLine is the shell line (cmd.exe on Windows, sh elsewhere) that
// installs t, getting Node.js first (winget on Windows, Homebrew on macOS)
// when t needs npm and it is missing. "" and an error when that can't be done
// here.
func InstallLine(t Tool) (string, error) {
	if t.Install == "" {
		return "", fmt.Errorf("collab can't install %s", t.Name)
	}
	if t.Needs != "npm" || Installed("npm") {
		return t.Install, nil
	}
	switch {
	case runtime.GOOS == "windows" && Installed("winget"):
		return "winget install --id OpenJS.NodeJS.LTS -e --source winget --accept-package-agreements --accept-source-agreements && " + t.Install, nil
	case runtime.GOOS == "darwin" && Installed("brew"):
		return "brew install node && " + t.Install, nil
	}
	return "", fmt.Errorf("%s needs Node.js to install: get it from nodejs.org, then press Build again", t.Name)
}

// brewDirs are Homebrew's program folders on macOS (Apple silicon, Intel).
var brewDirs = []string{"/opt/homebrew/bin", "/usr/local/bin"}

// extraBinDirs are places installers put programs that may not be on the
// PATH of an already running process.
func extraBinDirs() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	dirs := []string{
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, ".opencode", "bin"), // OpenCode's own installer
	}
	if runtime.GOOS == "windows" {
		if ad := os.Getenv("APPDATA"); ad != "" {
			dirs = append(dirs, filepath.Join(ad, "npm")) // npm install -g
		}
		// where the Node.js installer puts node and npm, so npm works in the
		// same window that just installed it
		if pf := os.Getenv("ProgramFiles"); pf != "" {
			dirs = append(dirs, filepath.Join(pf, "nodejs"))
		}
		// where the Git installer puts git.exe
		for _, env := range []string{"ProgramFiles", "LOCALAPPDATA"} {
			if root := os.Getenv(env); root != "" {
				sub := "Git"
				if env == "LOCALAPPDATA" {
					sub = filepath.Join("Programs", "Git")
				}
				dirs = append(dirs, filepath.Join(root, sub, "cmd"))
			}
		}
	}
	if runtime.GOOS == "darwin" {
		// Homebrew's folders: an app opened from Finder gets only the system
		// PATH, so brew, node, npm and what npm installs are not on it
		dirs = append(dirs, brewDirs...)
	}
	if runtime.GOOS != "windows" {
		dirs = append(dirs, filepath.Join(home, ".npm-global", "bin")) // a common npm prefix
	}
	return dirs
}

// Installed reports whether a program can be found, also looking in the
// usual installer folders that may not be on PATH yet.
func Installed(name string) bool {
	if _, err := exec.LookPath(name); err == nil {
		return true
	}
	exts := []string{""}
	if runtime.GOOS == "windows" {
		exts = []string{".exe", ".cmd", ".bat"}
	}
	for _, d := range extraBinDirs() {
		for _, e := range exts {
			if _, err := os.Stat(filepath.Join(d, name+e)); err == nil {
				return true
			}
		}
	}
	return false
}

// PathWithExtras is PATH with the installer folders added, so a tool that
// was just installed can be started in the same terminal.
func PathWithExtras() string {
	p := os.Getenv("PATH")
	have := map[string]bool{}
	for _, d := range filepath.SplitList(p) {
		have[strings.ToLower(filepath.Clean(d))] = true
	}
	for _, d := range extraBinDirs() {
		if !have[strings.ToLower(filepath.Clean(d))] {
			p = d + string(os.PathListSeparator) + p
		}
	}
	return p
}
