package templates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCopyWritesEveryTemplateOnce(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "GAME.md"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	wrote, err := Copy(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(wrote) != len(Files)-1 {
		t.Errorf("wrote %v, want every template but GAME.md", wrote)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "GAME.md")); string(b) != "mine" {
		t.Errorf("existing GAME.md was overwritten")
	}
}

func TestRefreshUpdatesOnlyTheRules(t *testing.T) {
	dir := t.TempDir()
	write := func(name, s string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(dir, name))
		return string(b)
	}
	write("AGENTS.md", "old rules")
	write("GAME.md", "our game")

	wrote, err := Refresh(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(wrote) != 2 { // AGENTS.md was old, CLAUDE.md missing
		t.Fatalf("wrote %v", wrote)
	}
	want, _ := Game.ReadFile("game/AGENTS.md")
	if read("AGENTS.md") != string(want) {
		t.Error("AGENTS.md was not updated")
	}
	if read("GAME.md") != "our game" {
		t.Error("GAME.md belongs to the game and must not change")
	}

	// current already, even with the CRLF endings a Windows checkout has
	write("AGENTS.md", strings.ReplaceAll(string(want), "\n", "\r\n"))
	if wrote, err := Refresh(dir); err != nil || len(wrote) != 0 {
		t.Fatalf("second refresh wrote %v, %v", wrote, err)
	}
}
