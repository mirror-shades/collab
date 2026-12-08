package main

import (
	"os"
	"path/filepath"
	"testing"

	"collab/internal/config"
	"collab/internal/game"
)

func TestFolderName(t *testing.T) {
	for in, want := range map[string]string{
		"My Cool Game":    "my_cool_game",
		"  space--race! ": "space_race",
		"!!!":             "",
	} {
		if got := folderName(in); got != want {
			t.Errorf("folderName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNewGame(t *testing.T) {
	cfgDir, dev := t.TempDir(), t.TempDir()
	t.Setenv("COLLAB_CONFIG_DIR", cfgDir)
	if err := (&config.Config{DevDir: dev}).Save(); err != nil {
		t.Fatal(err)
	}

	app := &App{}
	p, err := app.NewGame("Space Race")
	if err != nil {
		t.Fatal(err)
	}
	if p.Dir != filepath.Join(dev, "space_race") {
		t.Fatalf("dir = %s", p.Dir)
	}
	for _, f := range []string{"AGENTS.md", ".gitignore"} {
		if _, err := os.Stat(filepath.Join(p.Dir, f)); err != nil {
			t.Errorf("missing %s", f)
		}
	}
	if !game.IsRepo(p.Dir) {
		t.Error("not a git repo")
	}
	if s := app.SubmitState(); s.Can || s.Reason == "" {
		t.Errorf("a local game should not be submittable: %+v", s)
	}
	if _, err := app.NewGame("Space Race"); err == nil {
		t.Error("second NewGame into a non-empty folder should fail")
	}
}
