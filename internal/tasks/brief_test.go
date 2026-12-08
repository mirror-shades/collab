package tasks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteBrief(t *testing.T) {
	dir := t.TempDir()
	task := &Task{ID: "42", Title: "Snappier jump", Notes: "feels floaty", Comments: []Comment{{By: "Sam", Text: "maybe coyote time?"}}}
	if err := WriteBrief(dir, task); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, ".collab", "task.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# Task #42: Snappier jump", "feels floaty", "**Sam:**", "coyote time"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("brief missing %q:\n%s", want, b)
		}
	}

	if err := WriteBrief(dir, nil); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(filepath.Join(dir, ".collab", "task.md"))
	if !strings.HasPrefix(string(b), "# No task") {
		t.Errorf("stale brief left behind:\n%s", b)
	}
}
