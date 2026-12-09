package game

import (
	"testing"

	"collab/internal/config"
)

func TestToolsAreTheThree(t *testing.T) {
	var ids []string
	for _, tool := range Tools() {
		ids = append(ids, tool.ID)
		if tool.Command == "" || tool.Install == "" {
			t.Errorf("%s has no command or installer", tool.ID)
		}
	}
	if len(ids) != 3 || ids[0] != "claude" || ids[1] != "gpt" || ids[2] != "opencode" {
		t.Fatalf("tools = %v", ids)
	}
}

func TestHarnessTool(t *testing.T) {
	if tool, err := HarnessTool(&config.Config{Harness: "gpt"}); err != nil || tool.Command != "codex" {
		t.Fatalf("gpt = %+v, %v", tool, err)
	}
	// the old "type your own command" choice, and no choice at all
	for _, h := range []string{"custom", ""} {
		if _, err := HarnessTool(&config.Config{Harness: h}); err == nil {
			t.Errorf("%q should send you back to setup", h)
		}
	}
}

func TestInstallLineNeedsNode(t *testing.T) {
	t.Setenv("PATH", "")
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("ProgramFiles", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	saved := brewDirs
	brewDirs = nil // a Mac with Homebrew's npm would pass otherwise
	t.Cleanup(func() { brewDirs = saved })
	codex, _ := ToolByID("gpt")
	// no npm and no winget here: say what to get instead of failing later
	if _, err := InstallLine(codex); err == nil {
		t.Fatal("expected an error without npm or winget")
	}
	// these two install without Node.js
	for _, id := range []string{"claude", "opencode"} {
		tool, _ := ToolByID(id)
		if line, err := InstallLine(tool); err != nil || line != tool.Install {
			t.Fatalf("%s = %q, %v", id, line, err)
		}
	}
}
