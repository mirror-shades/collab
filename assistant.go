package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"collab/internal/tasks"
)

// The assistant that BUILD opens can't use the window, so the app answers
// commands of its own for it (the collab skill documents them; the launcher puts
// this executable in COLLAB_APP). These are the task board's:
//
//	collab task list [--all]         the board: open tasks, or every one
//	collab task show [id]            a task with its discussion
//	collab task comment [id] "text"  post to a task's discussion (- reads stdin)
//	collab task add "title" [-]      put a follow-up on the board, details from stdin
//	collab task add "title" - --bug|--feature   the window's + New, for the person
//	collab task assign [id]          put the person on a task; unassign takes them off
//	collab task done [id]            mark a task finished
//
// Without an id they work on the task the assistant was opened for
// (COLLAB_TASK); the collab skill says when the assistant may touch others. done
// is the assistant's to call: SUBMIT sends whatever is on the branch,
// which may be several tasks or part of one, so it can't tell when a task
// is finished. Every command takes --json.

// maxComment keeps a runaway assistant from posting a wall of text.
const maxComment = 4000

// maxTitle keeps task titles readable on the board.
const maxTitle = 120

// commentPrefix marks a comment as the assistant's: it is posted from the
// person's own account, so without it the team couldn't tell who wrote it.
const commentPrefix = "🤖 Assistant: "

const taskUsage = `usage: collab task list [--all] | show [id] | comment [id] "text"|- | add "title" [-] [--bug|--feature] | assign [id] | unassign [id] | done [id]`

// runTaskCommand handles `collab task ...` and returns the exit code.
func runTaskCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fail := func(format string, a ...any) int {
		fmt.Fprintf(stderr, "collab: "+format+"\n", a...)
		return 1
	}
	args, asJSON := takeFlag(args, "--json")
	if len(args) == 0 {
		return fail("%s", taskUsage)
	}
	own := strings.TrimPrefix(strings.TrimSpace(os.Getenv("COLLAB_TASK")), "#")
	// taskID is the id given as args[at], or the assistant's own task
	taskID := func(at int) (string, bool) {
		if len(args) > at {
			id := strings.TrimPrefix(strings.TrimSpace(args[at]), "#")
			return id, id != ""
		}
		return own, own != ""
	}
	const noTask = "no task: the assistant was opened without one (COLLAB_TASK is empty), so name the task: collab task list shows them"

	a := agentApp()
	cfg := a.snapshot()
	name := personName(cfg)
	readStdin := func() (string, error) {
		b, err := io.ReadAll(io.LimitReader(stdin, maxComment+1))
		return strings.TrimSpace(string(b)), err
	}
	printJSON := func(v any) int {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(v); err != nil {
			return fail("%v", err)
		}
		return 0
	}
	switch args[0] {
	case "list":
		rest, all := takeFlag(args[1:], "--all")
		if len(rest) != 0 {
			return fail("usage: collab task list [--all]")
		}
		list, err := tasks.Load(cfg)
		if err != nil {
			return fail("could not read the board: %v", err)
		}
		shown := []tasks.Task{}
		for _, t := range list {
			if all || !tasks.Done(t) {
				shown = append(shown, t)
			}
		}
		if asJSON {
			return printJSON(shown)
		}
		if len(shown) == 0 {
			fmt.Fprintln(stdout, "The board has no open tasks.")
		}
		for _, t := range shown {
			fmt.Fprintf(stdout, "#%s [%s] %s", t.ID, t.Status, t.Title)
			if len(t.Assigned) > 0 {
				names := make([]string, len(t.Assigned))
				for i, p := range t.Assigned {
					names[i] = p.Name
					if names[i] == "" {
						names[i] = p.Login
					}
				}
				fmt.Fprintf(stdout, " (assigned: %s)", strings.Join(names, ", "))
			}
			if t.ID == own {
				fmt.Fprint(stdout, " <- your task")
			}
			fmt.Fprintln(stdout)
		}
		return 0

	case "add":
		rest, bug := takeFlag(args[1:], "--bug")
		rest, feature := takeFlag(rest, "--feature")
		if len(rest) < 1 || len(rest) > 2 || (len(rest) == 2 && rest[1] != "-") || bug && feature {
			return fail("usage: collab task add \"title\" [-] [--bug|--feature] (- reads the details from stdin)")
		}
		title := strings.Join(strings.Fields(rest[0]), " ")
		if title == "" {
			return fail("the task needs a title")
		}
		if len(title) > maxTitle {
			return fail("the title is too long (over %d characters); put the rest in the details", maxTitle)
		}
		details := ""
		if len(rest) == 2 {
			var err error
			if details, err = readStdin(); err != nil {
				return fail("could not read the details: %v", err)
			}
			if len(details) > maxComment {
				return fail("the details are too long (over %d characters); keep them short", maxComment)
			}
		}
		if bug || feature {
			// the person's own idea, as + New puts it on the board
			kind := "feature"
			if bug {
				kind = "bug"
			}
			if err := a.AddTask(kind, title, details); err != nil {
				return fail("could not add the task: %v", err)
			}
			fmt.Fprintf(stdout, "Added to the board: %s: %s\n", tidyName(kind), title)
			return 0
		}
		if own != "" {
			details = strings.TrimSpace(details + "\n\nRaised while working on task #" + own + ".")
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
		if len(args) > 2 {
			return fail("usage: collab task show [id]")
		}
		id, ok := taskID(1)
		if !ok {
			return fail("%s", noTask)
		}
		t, err := tasks.GetWithComments(cfg, id)
		if err != nil {
			return fail("could not read task #%s: %v", id, err)
		}
		if id == own && cfg.GameDir != "" {
			_ = tasks.WriteBrief(cfg.GameDir, t) // keep .collab/task.md current too
		}
		if asJSON {
			return printJSON(t)
		}
		fmt.Fprint(stdout, tasks.Brief(t))
		return 0

	case "comment":
		if len(args) < 2 || len(args) > 3 {
			return fail("usage: collab task comment [id] \"text\" (or - to read it from stdin)")
		}
		id, ok := own, own != ""
		if len(args) == 3 {
			id, ok = taskID(1)
		}
		if !ok {
			return fail("%s", noTask)
		}
		text := args[len(args)-1]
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

	case "assign", "unassign":
		if len(args) > 2 {
			return fail("usage: collab task %s [id]", args[0])
		}
		id, ok := taskID(1)
		if !ok {
			return fail("%s", noTask)
		}
		on := args[0] == "assign"
		if _, err := tasks.Get(cfg, id); err != nil {
			return fail("could not read task #%s: %v", id, err)
		}
		if err := tasks.Assign(cfg, id, on); err != nil {
			return fail("could not change who is on task #%s: %v", id, err)
		}
		if on {
			fmt.Fprintf(stdout, "%s is on task #%s.\n", name, id)
		} else {
			fmt.Fprintf(stdout, "%s is off task #%s.\n", name, id)
		}
		return 0

	case "done":
		if len(args) > 2 {
			return fail("usage: collab task done [id] (post anything the team should know with comment first)")
		}
		id, ok := taskID(1)
		if !ok {
			return fail("%s", noTask)
		}
		if err := tasks.Complete(cfg, id, ""); err != nil {
			return fail("could not mark task #%s done: %v", id, err)
		}
		fmt.Fprintf(stdout, "Task #%s is marked done.\n", id)
		return 0
	}
	return fail("unknown command %q\n%s", args[0], taskUsage)
}
