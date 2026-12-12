package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"collab/internal/tasks"
)

func TestTaskCommand(t *testing.T) {
	dir := boardGame(t, fakeBoard(t))
	app := &App{}
	if err := app.AddTask("feature", "make the jump snappier", "Shorter wind-up before the jump."); err != nil {
		t.Fatal(err)
	}
	id := app.Tasks()[0].ID

	run := func(stdin string, args ...string) (int, string, string) {
		var out, errOut bytes.Buffer
		code := runTaskCommand(args, strings.NewReader(stdin), &out, &errOut)
		return code, out.String(), errOut.String()
	}

	t.Setenv("COLLAB_TASK", "")
	if code, _, e := run("", "show"); code == 0 || !strings.Contains(e, "no task") {
		t.Fatalf("without a task: code %d, %q", code, e)
	}

	t.Setenv("COLLAB_TASK", id)
	if code, _, e := run("", "comment", "Done: jump is snappier, press PLAY to try it."); code != 0 {
		t.Fatalf("comment: %s", e)
	}
	if code, _, e := run("line one\nline two\n", "comment", "-"); code != 0 {
		t.Fatalf("comment from stdin: %s", e)
	}
	if code, _, _ := run("", "comment", "   "); code == 0 {
		t.Fatal("empty comment was posted")
	}
	if code, _, _ := run("", "comment", strings.Repeat("x", maxComment+1)); code == 0 {
		t.Fatal("oversized comment was posted")
	}

	code, out, e := run("", "show")
	if code != 0 {
		t.Fatalf("show: %s", e)
	}
	for _, want := range []string{"make the jump snappier", commentPrefix + "Done: jump is snappier", "line one\nline two"} {
		if !strings.Contains(out, want) {
			t.Errorf("show missing %q:\n%s", want, out)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".collab", "task.md")); string(b) != out {
		t.Errorf("task.md not refreshed:\n%s", b)
	}

	if code, out, e := run("Pooling or not? Needs a profile on a slow laptop.", "add", "Decide how bullets are reused", "-"); code != 0 || !strings.Contains(out, "Added task #") {
		t.Fatalf("add: %d %q %q", code, out, e)
	}
	list := app.Tasks()
	added := list[len(list)-1]
	if added.Title != "Decide how bullets are reused" || len(added.Comments) != 1 ||
		!strings.Contains(added.Comments[0].Text, "Needs a profile") ||
		!strings.Contains(added.Comments[0].Text, "Raised while working on task #"+id) {
		t.Fatalf("added task = %+v", added)
	}
	if code, _, _ := run("", "add", strings.Repeat("x", maxTitle+1)); code == 0 {
		t.Fatal("oversized title was accepted")
	}

	t.Setenv("COLLAB_TASK", "")
	if code, _, e := run("", "add", "A follow-up with no task open"); code != 0 {
		t.Fatalf("add without a task: %s", e)
	}

	if code, _, _ := run("", "done"); code == 0 {
		t.Fatal("done without a task was accepted")
	}

	// the assistant closes its own task, without a comment
	t.Setenv("COLLAB_TASK", id)
	got, err := tasks.GetWithComments(app.snapshot(), id)
	if err != nil {
		t.Fatal(err)
	}
	before := len(got.Comments)
	if code, _, _ := run("", "done", "now"); code == 0 {
		t.Fatal("closed a task called \"now\"")
	}
	if code, out, e := run("", "done"); code != 0 || !strings.Contains(out, "#"+id) {
		t.Fatalf("done: %d %q %q", code, out, e)
	}
	if got, err := tasks.GetWithComments(app.snapshot(), id); err != nil || !tasks.Done(*got) || len(got.Comments) != before {
		t.Fatalf("after done the task is %+v", got)
	}

	t.Setenv("COLLAB_TASK", "999")
	if code, _, _ := run("", "done"); code == 0 {
		t.Fatal("closed a task that isn't on the board")
	}
	if code, _, _ := run("", "show"); code == 0 {
		t.Fatal("showed a task that isn't on the board")
	}
	if code, _, _ := run("", "comment", "hi"); code == 0 {
		t.Fatal("commented on a task that isn't on the board")
	}
}
