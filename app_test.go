package main

import (
	"os"
	"path/filepath"
	"testing"

	"collab/internal/config"
	"collab/internal/game"
)

func TestStatusAndTasks(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COLLAB_CONFIG_DIR", dir)

	cfg := &config.Config{Name: "Sam", GameDir: dir, Harness: "opencode"}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}

	app := &App{}
	if err := app.AddTask("make the jump snappier"); err != nil {
		t.Fatal(err)
	}

	st := app.Status()
	if st.Assistant != "OpenCode" {
		t.Fatalf("assistant = %q", st.Assistant)
	}
	if st.TasksOpen != 1 {
		t.Fatalf("open tasks = %d, want 1", st.TasksOpen)
	}

	list := app.Tasks()
	if len(list) != 1 || list[0].Title != "make the jump snappier" {
		t.Fatalf("tasks = %+v", list)
	}
}

func TestUpdateWithoutRepo(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COLLAB_CONFIG_DIR", dir)

	cfg := &config.Config{GameDir: dir}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}

	app := &App{}
	if _, err := app.Update(); err == nil {
		t.Fatal("expected an error for a folder that is not a repo")
	}
}

func TestProjectsAndComments(t *testing.T) {
	cfgDir := t.TempDir()
	dev := t.TempDir()
	t.Setenv("COLLAB_CONFIG_DIR", cfgDir)

	app := &App{}
	if s := app.GetSetup(); s.Joined || s.Configured {
		t.Fatalf("a fresh app should ask for an invite first: %+v", s)
	}

	// joined: the studio server is unreachable here, which Projects reports
	const forge = "http://127.0.0.1:1"
	if err := (&config.Config{ForgeURL: forge, Token: "tok", Org: "studio", ForgeUser: "sam"}).Save(); err != nil {
		t.Fatal(err)
	}
	app = &App{}
	if err := app.SaveSetup("claude", dev); err != nil {
		t.Fatal(err)
	}
	if s := app.GetSetup(); !s.Joined || !s.Configured || s.Harness != "claude" || s.User != "sam" {
		t.Fatalf("setup = %+v", s)
	}
	if err := app.SaveSetup("custom", dev); err == nil {
		t.Fatal("custom is no longer an assistant")
	}

	// a downloaded studio game, a repo from somewhere else, and a plain folder
	godot := filepath.Join(dev, "our_game")
	os.MkdirAll(godot, 0o755)
	os.WriteFile(filepath.Join(godot, "project.godot"), []byte("[application]\nconfig/name=\"Our Game\"\n"), 0o644)
	game.GitRun(godot, "init", "-q")
	game.GitRun(godot, "remote", "add", "origin", forge+"/studio/our_game.git")
	other := filepath.Join(dev, "pong-2")
	os.MkdirAll(other, 0o755)
	game.GitRun(other, "init", "-q")
	game.GitRun(other, "remote", "add", "origin", "https://elsewhere.test/me/pong.git")
	os.MkdirAll(filepath.Join(dev, "notes"), 0o755)

	lib, err := app.Projects()
	if err != nil {
		t.Fatal(err)
	}
	// only the studio game, and a note that the server could not be reached
	if list := lib.Games; len(list) != 1 || list[0].Name != "Our Game" || lib.Problem == "" {
		t.Fatalf("projects = %+v", lib)
	}

	if err := app.OpenProject(godot); err != nil {
		t.Fatal(err)
	}
	if st := app.Status(); st.Game != "Our Game" || st.Assistant != "Claude Code" {
		t.Fatalf("status = %+v", st)
	}

	// tasks of a studio game live on the server; a folder with no remote
	// keeps them on this computer, which this test can check offline
	offline := filepath.Join(dev, "offline")
	os.MkdirAll(offline, 0o755)
	os.WriteFile(filepath.Join(offline, "project.godot"), []byte("[application]\n"), 0o644)
	if err := app.OpenProject(offline); err != nil {
		t.Fatal(err)
	}

	if err := app.AddTask("Bug: double jump"); err != nil {
		t.Fatal(err)
	}
	id := app.Tasks()[0].ID
	if err := app.Comment(id, "maybe gate it behind a perk"); err != nil {
		t.Fatal(err)
	}
	got := app.Tasks()[0].Comments
	if len(got) != 1 || got[0].Text != "maybe gate it behind a perk" || got[0].By == "" {
		t.Fatalf("comments = %+v", got)
	}
}

// An invite code survives closing the app before setup redeems it.
func TestInviteRemembered(t *testing.T) {
	t.Setenv("COLLAB_CONFIG_DIR", t.TempDir())

	if err := (&App{}).SaveInvite("  abc123 "); err != nil {
		t.Fatal(err)
	}
	// a new App is a new run: it reads the config from disk
	if s := (&App{}).GetSetup(); s.Invite != "abc123" || s.Joined {
		t.Fatalf("setup after restart = %+v", s)
	}
	if err := (&App{}).SaveInvite(""); err != nil {
		t.Fatal(err)
	}
	if s := (&App{}).GetSetup(); s.Invite != "" {
		t.Fatalf("invite not forgotten: %q", s.Invite)
	}
}

func TestExistingDir(t *testing.T) {
	dir := t.TempDir()
	if got := existingDir(filepath.Join(dir, "game_dev", "deeper")); got != dir {
		t.Fatalf("existingDir = %q, want %q", got, dir)
	}
	if got := existingDir(""); got != "" {
		t.Fatalf("existingDir(\"\") = %q", got)
	}
}
