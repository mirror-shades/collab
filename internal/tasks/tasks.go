// Package tasks is the task board: the open game's issue tracker on the
// studio server. A game that is not on the server has no board.
package tasks

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"collab/internal/config"
	"collab/internal/forge"
)

// ErrNoBoard is returned by changes to the board of a game that is not on
// the studio server.
var ErrNoBoard = errors.New("this game is not on the studio server")

// Task is one item on the board.
type Task struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Status   string    `json:"status"`
	Assigned []Person  `json:"assigned"` // who has put themselves on it
	Notes    string    `json:"notes"`
	Comments []Comment `json:"comments,omitempty"`
}

// Person is someone assigned to a task.
type Person struct {
	Login  string `json:"login"` // for matching "mine"
	Name   string `json:"name"`  // for showing: several accounts can share a name
	Avatar string `json:"avatar,omitempty"`
}

// Comment is one message in a task's discussion.
type Comment struct {
	By     string `json:"by"` // login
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

// board is the issue tracker of the open game's repository.
type board struct {
	c           *forge.Client
	owner, repo string
}

// open returns the open game's board, or ErrNoBoard.
func open(cfg *config.Config) (*board, error) {
	if cfg.ForgeURL == "" || cfg.RepoURL == "" || cfg.Token == "" {
		return nil, ErrNoBoard
	}
	owner, repo, err := forge.SplitRepoURL(cfg.RepoURL)
	if err != nil {
		return nil, err
	}
	return &board{c: forge.New(cfg.ForgeURL, cfg.Token), owner: owner, repo: repo}, nil
}

// openIssue returns the board and the issue number of task id.
func openIssue(cfg *config.Config, id string) (*board, int, error) {
	b, err := open(cfg)
	if err != nil {
		return nil, 0, err
	}
	n, err := strconv.Atoi(id)
	if err != nil {
		return nil, 0, fmt.Errorf("bad task id %q", id)
	}
	return b, n, nil
}

// Load returns all tasks; none for a game that is not on the server.
func Load(cfg *config.Config) ([]Task, error) {
	b, err := open(cfg)
	if errors.Is(err, ErrNoBoard) {
		return []Task{}, nil
	}
	if err != nil {
		return nil, err
	}
	issues, err := b.c.ListIssues(b.owner, b.repo)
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
		out = append(out, fromIssue(i))
	}

	// Comments come in one repo-wide listing rather than one call per issue.
	// They are extra: if they cannot be read, the board still loads.
	if byIssue, err := b.comments(); err == nil {
		for k := range out {
			out[k].Comments = byIssue[out[k].ID]
		}
	}
	return out, nil
}

// Get returns one task, without its discussion: a single request.
func Get(cfg *config.Config, id string) (*Task, error) {
	b, n, err := openIssue(cfg, id)
	if err != nil {
		return nil, err
	}
	return b.get(n)
}

// GetWithComments returns one task with its discussion. As on the board,
// the discussion is extra: the task comes back even if it cannot be read.
func GetWithComments(cfg *config.Config, id string) (*Task, error) {
	b, n, err := openIssue(cfg, id)
	if err != nil {
		return nil, err
	}
	t, err := b.get(n)
	if err != nil {
		return nil, err
	}
	if byIssue, err := b.comments(); err == nil {
		t.Comments = byIssue[t.ID]
	}
	return t, nil
}

func (b *board) get(n int) (*Task, error) {
	issue, err := b.c.GetIssue(b.owner, b.repo, n)
	if err != nil {
		return nil, err
	}
	if issue.PullRequest != nil {
		return nil, fmt.Errorf("task #%d is not on the board", n)
	}
	t := fromIssue(*issue)
	return &t, nil
}

// Create adds a new task. details, the description, become its notes,
// ahead of who reported it.
func Create(cfg *config.Config, title, details, author string) (Task, error) {
	b, err := open(cfg)
	if err != nil {
		return Task{}, err
	}
	body := strings.TrimSpace(details)
	if author != "" {
		body = strings.TrimSpace(body + "\n\nReported by " + author)
	}
	issue, err := b.c.CreateIssue(b.owner, b.repo, title, body)
	if err != nil {
		return Task{}, err
	}
	return Task{ID: strconv.Itoa(issue.Number), Title: issue.Title, Status: issue.State}, nil
}

// Assign puts this person on a task, or (on false) takes them off it.
// Everyone else assigned stays: several people can share a task, and each
// only ever adds or removes themselves.
func Assign(cfg *config.Config, id string, on bool) error {
	b, n, err := openIssue(cfg, id)
	if err != nil {
		return err
	}
	login, err := b.login(cfg)
	if err != nil {
		return err
	}
	issue, err := b.c.GetIssue(b.owner, b.repo, n)
	if err != nil {
		return err
	}
	logins := []string{}
	already := false
	for _, a := range issue.Assignees {
		if a == nil {
			continue
		}
		if strings.EqualFold(a.Login, login) {
			already = true
			continue
		}
		logins = append(logins, a.Login)
	}
	if already == on {
		return nil // nothing to change
	}
	if on {
		logins = append(logins, login)
	}
	_, err = b.c.EditIssue(b.owner, b.repo, n, map[string]any{"assignees": logins})
	return err
}

// Complete closes a task, posting notes to its discussion first.
func Complete(cfg *config.Config, id, notes string) error {
	b, n, err := openIssue(cfg, id)
	if err != nil {
		return err
	}
	if notes != "" {
		if err := b.c.CommentIssue(b.owner, b.repo, n, notes); err != nil {
			return err
		}
	}
	_, err = b.c.EditIssue(b.owner, b.repo, n, map[string]any{"state": "closed"})
	return err
}

// AddComment appends a message to a task's discussion. It is posted as the
// person's own forge account, which is what the board shows as its author,
// so the text needs no name.
func AddComment(cfg *config.Config, id, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return fmt.Errorf("write something first")
	}
	b, n, err := openIssue(cfg, id)
	if err != nil {
		return err
	}
	return b.c.CommentIssue(b.owner, b.repo, n, text)
}

// Me is the name the board uses for this person: their forge login when the
// game is on the server (that is what tasks are assigned to), else the name
// from setup.
func Me(cfg *config.Config) string {
	if b, err := open(cfg); err == nil {
		if login, err := b.login(cfg); err == nil {
			cfg.ForgeUser = login // remember it for this run
			return login
		}
	}
	return cfg.Name
}

func (b *board) login(cfg *config.Config) (string, error) {
	if cfg.ForgeUser != "" {
		return cfg.ForgeUser, nil
	}
	u, err := b.c.CurrentUser()
	if err != nil {
		return "", err
	}
	return u.Login, nil
}

// comments reads the repo's recent comments, grouped by task id.
func (b *board) comments() (map[string][]Comment, error) {
	list, err := b.c.ListRepoComments(b.owner, b.repo, 10)
	if err != nil {
		return nil, err
	}
	byIssue := map[string][]Comment{}
	for _, cm := range list {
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
	return byIssue, nil
}

func fromIssue(i forge.Issue) Task {
	t := Task{
		ID:     strconv.Itoa(i.Number),
		Title:  i.Title,
		Status: i.State,
		Notes:  i.Body,
	}
	t.Assigned = []Person{}
	for _, a := range i.Assignees {
		if a != nil {
			t.Assigned = append(t.Assigned, Person{Login: a.Login, Name: a.Name(), Avatar: a.AvatarURL})
		}
	}
	return t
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
		if len(t.Assigned) > 0 {
			names := make([]string, len(t.Assigned))
			for i, p := range t.Assigned {
				names[i] = who(p.Name, p.Login)
			}
			fmt.Fprintf(&b, "Assigned: %s\n\n", strings.Join(names, ", "))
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

// who names a person for the brief: "Logan (logan-2)" when the display
// name and login differ, since several accounts can share a name.
func who(name, login string) string {
	if name == "" || strings.EqualFold(name, login) {
		return login
	}
	return name + " (" + login + ")"
}
