package main

import (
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
	if st.Assistant != "opencode" {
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
