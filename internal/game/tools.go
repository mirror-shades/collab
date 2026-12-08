package game

import (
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

// Tools lists the assistants offered in setup. "custom" means the person
// types their own command.
func Tools() []Tool {
	claudeInstall := "curl -fsSL https://claude.ai/install.sh | bash"
	if runtime.GOOS == "windows" {
		claudeInstall = `powershell -NoProfile -ExecutionPolicy Bypass -Command "irm https://claude.ai/install.ps1 | iex"`
	}
	return []Tool{
		{ID: "claude", Name: "Claude Code", Command: "claude", Install: claudeInstall},
		{ID: "gpt", Name: "Codex", Command: "codex", Install: "npm install -g @openai/codex", Needs: "npm"},
		{ID: "opencode", Name: "OpenCode", Command: "opencode", Install: "npm install -g opencode-ai", Needs: "npm"},
		{ID: "custom", Name: "Something else"},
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
	if t, ok := ToolByID(cfg.Harness); ok && t.ID != "custom" {
		return t.Name
	}
	if cfg.HarnessCmd != "" {
		return cfg.HarnessCmd
	}
	return cfg.Harness
}

// extraBinDirs are places installers put programs that may not be on the
// PATH of an already running process.
func extraBinDirs() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	dirs := []string{filepath.Join(home, ".local", "bin")}
	if runtime.GOOS == "windows" {
		if ad := os.Getenv("APPDATA"); ad != "" {
			dirs = append(dirs, filepath.Join(ad, "npm"))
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
