package main

import (
	"os"
	"path/filepath"
	"testing"

	"collab/internal/config"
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
	if err := app.SaveSetup("claude", "", dev); err != nil {
		t.Fatal(err)
	}
	if s := app.GetSetup(); !s.Configured || s.HarnessCmd != "claude" {
		t.Fatalf("setup = %+v", s)
	}
	if err := app.SaveSetup("custom", "", dev); err == nil {
		t.Fatal("custom without a command should fail")
	}

	// a Godot project with a name, a bare git folder, and a plain folder
	godot := filepath.Join(dev, "our_game")
	os.MkdirAll(godot, 0o755)
	os.WriteFile(filepath.Join(godot, "project.godot"), []byte("[application]\nconfig/name=\"Our Game\"\n"), 0o644)
	pong := filepath.Join(dev, "pong-2")
	os.MkdirAll(filepath.Join(pong, ".git"), 0o755)
	os.MkdirAll(filepath.Join(dev, "notes"), 0o755)

	lib, err := app.Projects()
	if err != nil {
		t.Fatal(err)
	}
	if list := lib.Games; len(list) != 2 || list[0].Name != "Our Game" || list[1].Name != "Pong 2" {
		t.Fatalf("projects = %+v", lib.Games)
	}

	if err := app.OpenProject(godot); err != nil {
		t.Fatal(err)
	}
	if st := app.Status(); st.Game != "Our Game" || st.Assistant != "Claude Code" {
		t.Fatalf("status = %+v", st)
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
