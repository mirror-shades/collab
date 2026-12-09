package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"collab/internal/tasks"
)

// The assistant that BUILD opens can't use the window, so the app answers a
// few commands of its own for it (AGENTS.md documents them; the launcher puts
// this executable in COLLAB_APP):
//
//	collab task show            print the task, with its latest discussion
//	collab task comment "text"  post to the task's discussion
//	collab task comment -       the same, reading the text from stdin
//	collab task add "title"     put a new task on the board
//	collab task add "title" -   the same, with details from stdin
//	collab task done            mark the task finished
//
// show, comment and done only ever touch the task the assistant was opened
// for (COLLAB_TASK), so an assistant can't write on other people's tasks.
// add is for open questions and follow-ups the assistant can't settle
// itself. done is the assistant's to call: SUBMIT sends whatever is on the
// branch, which may be several tasks or part of one, so it can't tell when
// a task is finished.

// maxComment keeps a runaway assistant from posting a wall of text.
const maxComment = 4000

// maxTitle keeps task titles readable on the board.
const maxTitle = 120

// commentPrefix marks a comment as the assistant's: it is posted from the
// person's own account, so without it the team couldn't tell who wrote it.
const commentPrefix = "🤖 Assistant: "

// runTaskCommand handles `collab task ...` and returns the exit code.
func runTaskCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fail := func(format string, a ...any) int {
		fmt.Fprintf(stderr, "collab: "+format+"\n", a...)
		return 1
	}
	if len(args) == 0 {
		return fail("usage: collab task show | comment \"text\" | comment - | add \"title\" [-] | done")
	}
	id := strings.TrimSpace(os.Getenv("COLLAB_TASK"))
	if id == "" && args[0] != "add" {
		return fail("no task: the assistant was opened without one (COLLAB_TASK is empty)")
	}

	cfg := (&App{}).snapshot()
	name := personName(cfg)
	readStdin := func() (string, error) {
		b, err := io.ReadAll(io.LimitReader(stdin, maxComment+1))
		return strings.TrimSpace(string(b)), err
	}
	switch args[0] {
	case "add":
		if len(args) < 2 || len(args) > 3 || (len(args) == 3 && args[2] != "-") {
			return fail("usage: collab task add \"title\" (add - to read details from stdin)")
		}
		title := strings.Join(strings.Fields(args[1]), " ")
		if title == "" {
			return fail("the task needs a title")
		}
		if len(title) > maxTitle {
			return fail("the title is too long (over %d characters); put the rest in the details", maxTitle)
		}
		details := ""
		if len(args) == 3 {
			var err error
			if details, err = readStdin(); err != nil {
				return fail("could not read the details: %v", err)
			}
			if len(details) > maxComment {
				return fail("the details are too long (over %d characters); keep them short", maxComment)
			}
		}
		if id != "" {
			details = strings.TrimSpace(details + "\n\nRaised while working on task #" + id + ".")
		}
		t, err := tasks.Create(cfg, title, "", name+"'s assistant")
		if err != nil {
			return fail("could not add the task: %v", err)
		}
		if details != "" {
			if err := tasks.AddComment(cfg, t.ID, commentPrefix+details); err != nil {
				return fail("added task #%s, but could not post its details: %v", t.ID, err)
			}
		}
		fmt.Fprintf(stdout, "Added task #%s: %s\n", t.ID, title)
		return 0

	case "show":
		t, err := tasks.GetWithComments(cfg, id)
		if err != nil {
			return fail("could not read task #%s: %v", id, err)
		}
		if cfg.GameDir != "" {
			_ = tasks.WriteBrief(cfg.GameDir, t) // keep .collab/task.md current too
		}
		fmt.Fprint(stdout, tasks.Brief(t))
		return 0

	case "comment":
		if len(args) != 2 {
			return fail("usage: collab task comment \"text\" (or - to read it from stdin)")
		}
		text := args[1]
		if text == "-" {
			var err error
			if text, err = readStdin(); err != nil {
				return fail("could not read the comment: %v", err)
			}
		}
		text = strings.TrimSpace(text)
		if text == "" {
			return fail("the comment is empty")
		}
		if len(text) > maxComment {
			return fail("the comment is too long (over %d characters); keep it short", maxComment)
		}
		if err := tasks.AddComment(cfg, id, commentPrefix+text); err != nil {
			return fail("could not post the comment: %v", err)
		}
		fmt.Fprintf(stdout, "Posted to task #%s.\n", id)
		return 0

	case "done":
		if len(args) != 1 {
			return fail("usage: collab task done (post anything the team should know with comment first)")
		}
		if err := tasks.Complete(cfg, id, ""); err != nil {
			return fail("could not mark task #%s done: %v", id, err)
		}
		fmt.Fprintf(stdout, "Task #%s is marked done.\n", id)
		return 0
	}
	return fail("unknown command %q: use show, comment, add or done", args[0])
}
