// Package tasks reads the shared task list and claims items.
//
// Tasks come from a published Google Sheet CSV when configured,
// otherwise from a local JSON file. Writes go to a small web endpoint
// when configured, otherwise back to the local file.
package tasks

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"collab/internal/config"
)

// Task is one item on the board.
type Task struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Status    string    `json:"status"`
	ClaimedBy string    `json:"claimed_by"`
	Notes     string    `json:"notes"`
	Comments  []Comment `json:"comments"`
}

// Comment is one message in a task's discussion.
type Comment struct {
	By   string `json:"by"`
	Text string `json:"text"`
}

// Done reports whether a task is finished.
func Done(t Task) bool {
	s := strings.ToLower(t.Status)
	return strings.Contains(s, "done") || strings.Contains(s, "complete") || strings.Contains(s, "✓")
}

// Load returns all tasks, from the sheet if configured, else locally.
func Load(cfg *config.Config) ([]Task, error) {
	if cfg.TasksCSV != "" {
		return loadCSV(cfg.TasksCSV)
	}
	return loadLocal()
}

// Create adds a new task.
func Create(cfg *config.Config, title, author string) (Task, error) {
	t := Task{ID: newID(), Title: title, Status: "open"}
	if cfg.TasksAPI != "" {
		err := post(cfg.TasksAPI, map[string]any{"action": "create", "by": author, "task": t})
		return t, err
	}
	all, err := loadLocal()
	if err != nil {
		return t, err
	}
	all = append(all, t)
	return t, saveLocal(all)
}

// Claim marks a task as taken by someone.
func Claim(cfg *config.Config, id, by string) error {
	if cfg.TasksAPI != "" {
		return post(cfg.TasksAPI, map[string]any{"action": "claim", "id": id, "by": by})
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
	if cfg.TasksAPI != "" {
		return post(cfg.TasksAPI, map[string]any{"action": "complete", "id": id, "by": cfg.Name, "notes": notes})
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
	if cfg.TasksAPI != "" {
		return post(cfg.TasksAPI, map[string]any{"action": "comment", "id": id, "by": by, "text": text})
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

func newID() string {
	return fmt.Sprintf("t%d", time.Now().Unix())
}

func loadCSV(url string) ([]Task, error) {
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tasks sheet returned %s", resp.Status)
	}

	records, err := csv.NewReader(resp.Body).ReadAll()
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return nil, nil
	}

	col := map[string]int{}
	for i, h := range records[0] {
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	cell := func(r []string, name string) string {
		i, ok := col[name]
		if !ok || i >= len(r) {
			return ""
		}
		return strings.TrimSpace(r[i])
	}

	var out []Task
	for n, r := range records[1:] {
		title := cell(r, "title")
		if title == "" {
			continue
		}
		id := cell(r, "id")
		if id == "" {
			id = fmt.Sprintf("row%d", n+2)
		}
		out = append(out, Task{
			ID:        id,
			Title:     title,
			Status:    cell(r, "status"),
			ClaimedBy: cell(r, "claimed_by"),
			Notes:     cell(r, "notes"),
			Comments:  parseComments(cell(r, "comments")),
		})
	}
	return out, nil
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

func post(url string, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Post(url, "application/json", bytes.NewReader(b))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("tasks endpoint returned %s", resp.Status)
	}
	return nil
}
