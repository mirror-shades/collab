// Package tasks is the task board.
//
// When a forge is configured, the board is the game repo's issue tracker.
// Otherwise tasks live in a local JSON file.
package tasks

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"collab/internal/config"
	"collab/internal/forge"
)

// Task is one item on the board.
type Task struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	ClaimedBy string `json:"claimed_by"` // login, for matching "mine"
	// who claimed it, for showing: display name and picture
	ClaimedName   string    `json:"claimed_name,omitempty"`
	ClaimedAvatar string    `json:"claimed_avatar,omitempty"`
	Notes         string    `json:"notes"`
	Comments      []Comment `json:"comments,omitempty"`
}

// Comment is one message in a task's discussion.
type Comment struct {
	By     string `json:"by"` // login, or a name for tasks kept locally
	Name   string `json:"name,omitempty"`
	Avatar string `json:"avatar,omitempty"`
	Text   string `json:"text"`
}

// Done reports whether a task is finished.
func Done(t Task) bool {
	s := strings.ToLower(t.Status)
	return strings.Contains(s, "done") || strings.Contains(s, "complete") ||
		strings.Contains(s, "closed") || strings.Contains(s, "✓")
}

// Load returns all tasks.
func Load(cfg *config.Config) ([]Task, error) {
	if c := forgeClient(cfg); c != nil {
		return loadIssues(cfg, c)
	}
	return loadLocal()
}

// Create adds a new task.
func Create(cfg *config.Config, title, author string) (Task, error) {
	if c := forgeClient(cfg); c != nil {
		owner, repo, err := forge.SplitRepoURL(cfg.RepoURL)
		if err != nil {
			return Task{}, err
		}
		body := ""
		if author != "" {
			body = "Reported by " + author
		}
		issue, err := c.CreateIssue(owner, repo, title, body)
		if err != nil {
			return Task{}, err
		}
		return Task{ID: strconv.Itoa(issue.Number), Title: issue.Title, Status: issue.State}, nil
	}

	t := Task{ID: newID(), Title: title, Status: "open"}
	all, err := loadLocal()
	if err != nil {
		return t, err
	}
	all = append(all, t)
	return t, saveLocal(all)
}

// Claim marks a task as taken by someone.
func Claim(cfg *config.Config, id, by string) error {
	if c := forgeClient(cfg); c != nil {
		owner, repo, err := forge.SplitRepoURL(cfg.RepoURL)
		if err != nil {
			return err
		}
		n, err := strconv.Atoi(id)
		if err != nil {
			return fmt.Errorf("bad task id %q", id)
		}
		login, err := forgeLogin(cfg, c)
		if err != nil {
			return err
		}
		issue, err := c.GetIssue(owner, repo, n)
		if err != nil {
			return err
		}
		for _, a := range issue.Assignees {
			if a.Login != login {
				return fmt.Errorf("already claimed by %s", a.Login)
			}
		}
		_, err = c.EditIssue(owner, repo, n, map[string]any{"assignees": []string{login}})
		return err
	}

	all, err := loadLocal()
	if err != nil {
		return err
	}
	found := false
	for i := range all {
		if all[i].ID != id {
			continue
		}
		found = true
		if all[i].ClaimedBy != "" && all[i].ClaimedBy != by {
			return fmt.Errorf("already claimed by %s", all[i].ClaimedBy)
		}
		all[i].ClaimedBy = by
		if all[i].Status == "" || all[i].Status == "open" {
			all[i].Status = "in progress"
		}
	}
	if !found {
		return fmt.Errorf("task %s not found", id)
	}
	return saveLocal(all)
}

// Complete marks a task done and appends notes.
func Complete(cfg *config.Config, id, notes string) error {
	if c := forgeClient(cfg); c != nil {
		owner, repo, err := forge.SplitRepoURL(cfg.RepoURL)
		if err != nil {
			return err
		}
		n, err := strconv.Atoi(id)
		if err != nil {
			return fmt.Errorf("bad task id %q", id)
		}
		if notes != "" {
			if err := c.CommentIssue(owner, repo, n, notes); err != nil {
				return err
			}
		}
		_, err = c.EditIssue(owner, repo, n, map[string]any{"state": "closed"})
		return err
	}

	all, err := loadLocal()
	if err != nil {
		return err
	}
	found := false
	for i := range all {
		if all[i].ID != id {
			continue
		}
		found = true
		all[i].Status = "done"
		if notes != "" {
			if all[i].Notes != "" {
				all[i].Notes += "\n"
			}
			all[i].Notes += strings.TrimSpace(notes)
		}
	}
	if !found {
		return fmt.Errorf("task %s not found", id)
	}
	return saveLocal(all)
}

// AddComment appends a message to a task's discussion.
func AddComment(cfg *config.Config, id, by, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return fmt.Errorf("write something first")
	}

	if c := forgeClient(cfg); c != nil {
		owner, repo, err := forge.SplitRepoURL(cfg.RepoURL)
		if err != nil {
			return err
		}
		n, err := strconv.Atoi(id)
		if err != nil {
			return fmt.Errorf("bad task id %q", id)
		}
		// The comment is posted as the person's own forge account, which is
		// what the board shows as its author, so the text needs no name.
		return c.CommentIssue(owner, repo, n, text)
	}

	all, err := loadLocal()
	if err != nil {
		return err
	}
	for i := range all {
		if all[i].ID == id {
			all[i].Comments = append(all[i].Comments, Comment{By: by, Text: text})
			return saveLocal(all)
		}
	}
	return fmt.Errorf("task %s not found", id)
}

// parseComments reads a sheet cell with one "Name: message" per line.
func parseComments(cell string) []Comment {
	var out []Comment
	for _, line := range strings.Split(cell, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		by, text, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(by) == "" || len(by) > 30 {
			out = append(out, Comment{Text: line})
			continue
		}
		out = append(out, Comment{By: strings.TrimSpace(by), Text: strings.TrimSpace(text)})
	}
	return out
}

func forgeClient(cfg *config.Config) *forge.Client {
	if cfg.ForgeURL == "" || cfg.RepoURL == "" || cfg.Token == "" {
		return nil
	}
	return forge.New(cfg.ForgeURL, cfg.Token)
}

func forgeLogin(cfg *config.Config, c *forge.Client) (string, error) {
	if cfg.ForgeUser != "" {
		return cfg.ForgeUser, nil
	}
	u, err := c.CurrentUser()
	if err != nil {
		return "", err
	}
	return u.Login, nil
}

func loadIssues(cfg *config.Config, c *forge.Client) ([]Task, error) {
	owner, repo, err := forge.SplitRepoURL(cfg.RepoURL)
	if err != nil {
		return nil, err
	}
	issues, err := c.ListIssues(owner, repo)
	if err != nil {
		return nil, err
	}

	out := make([]Task, 0, len(issues))
	for _, i := range issues {
		// Forgejo sends "pull_request": null for plain issues, so only a
		// non-nil pointer means this is really a pull request.
		if i.PullRequest != nil {
			continue
		}
		t := Task{
			ID:     strconv.Itoa(i.Number),
			Title:  i.Title,
			Status: i.State,
			Notes:  i.Body,
		}
		if len(i.Assignees) > 0 {
			a := i.Assignees[0]
			t.ClaimedBy, t.ClaimedName, t.ClaimedAvatar = a.Login, a.Name(), a.AvatarURL
		}
		out = append(out, t)
	}

	// Comments come in one repo-wide listing rather than one call per issue.
	// They are extra: if they cannot be read, the board still loads.
	if comments, err := c.ListRepoComments(owner, repo, 10); err == nil {
		byIssue := map[string][]Comment{}
		for _, cm := range comments {
			n := cm.Issue()
			if n == 0 {
				continue
			}
			c := Comment{Text: strings.TrimSpace(cm.Body)}
			if cm.User != nil {
				c.By, c.Name, c.Avatar = cm.User.Login, cm.User.Name(), cm.User.AvatarURL
			}
			id := strconv.Itoa(n)
			byIssue[id] = append(byIssue[id], c)
		}
		for k := range out {
			out[k].Comments = byIssue[out[k].ID]
		}
	}
	return out, nil
}

// Me is the name the board uses for this person: their forge login when the
// board is the forge's issue tracker (that is what tasks are assigned to),
// else the name from setup.
func Me(cfg *config.Config) string {
	if c := forgeClient(cfg); c != nil {
		if login, err := forgeLogin(cfg, c); err == nil {
			cfg.ForgeUser = login // remember it for this run
			return login
		}
	}
	return cfg.Name
}

func newID() string {
	return fmt.Sprintf("t%d", time.Now().UnixNano()) // two tasks in one second must differ
}

func localPath() (string, error) {
	d, err := config.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "tasks.json"), nil
}

func loadLocal() ([]Task, error) {
	p, err := localPath()
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Task
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func saveLocal(all []Task) error {
	p, err := localPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o644)
}

// WriteBrief writes .collab/task.md in the game folder: the task the
// assistant is about to work on, with its notes and discussion. With no task
// it says so, so a stale brief is never left behind.
func WriteBrief(gameDir string, t *Task) error {
	dir := filepath.Join(gameDir, ".collab")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "task.md"), []byte(Brief(t)), 0o644)
}

// Brief is the text of .collab/task.md for a task (nil: no task).
func Brief(t *Task) string {
	var b strings.Builder
	if t == nil {
		b.WriteString("# No task\n\nThe person opened the assistant without picking a task. Ask what they want to do.\n")
	} else {
		fmt.Fprintf(&b, "# Task #%s: %s\n\n", t.ID, t.Title)
		if t.ClaimedBy != "" {
			fmt.Fprintf(&b, "Claimed by: %s\n\n", who(t.ClaimedName, t.ClaimedBy))
		}
		b.WriteString("## Notes\n\n")
		if n := strings.TrimSpace(t.Notes); n != "" {
			b.WriteString(n + "\n")
		} else {
			b.WriteString("(none)\n")
		}
		if len(t.Comments) > 0 {
			b.WriteString("\n## Discussion\n")
			for _, c := range t.Comments {
				fmt.Fprintf(&b, "\n**%s:**\n%s\n", who(c.Name, c.By), strings.TrimSpace(c.Text))
			}
		}
	}
	return b.String()
}

// Find returns the task with the given id, or nil.
func Find(list []Task, id string) *Task {
	for i := range list {
		if list[i].ID == id {
			return &list[i]
		}
	}
	return nil
}

// who names a person for the brief: "Logan (logan-2)" when the display
// name and login differ, since several accounts can share a name.
func who(name, login string) string {
	if name == "" || strings.EqualFold(name, login) {
		return login
	}
	return name + " (" + login + ")"
}
