package tasks

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"collab/internal/config"
)

func TestIssueBoard(t *testing.T) {
	var patched []map[string]any
	var commented string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/repos/studio/game/issues":
			json.NewEncoder(w).Encode([]map[string]any{
				{"number": 3, "title": "snappier jump", "state": "open", "pull_request": nil, "assignees": []map[string]string{{"login": "sam"}}},
				{"number": 5, "title": "a pull request", "state": "open", "pull_request": map[string]any{}},
				{"number": 6, "title": "old thing", "state": "closed"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/repos/studio/game/issues/comments":
			if r.URL.Query().Get("page") != "1" {
				t.Errorf("comments page = %q, want only page 1", r.URL.Query().Get("page"))
			}
			// returned out of order on purpose; the board sorts by id
			json.NewEncoder(w).Encode([]map[string]any{
				{"id": 12, "body": "let's test the boss fight", "user": map[string]string{"login": "alex"}, "issue_url": "https://forge.example.com/studio/game/issues/3"},
				{"id": 11, "body": " gate it behind a perk ", "user": map[string]string{"login": "sam-2", "full_name": "Sam", "avatar_url": "https://forge.example.com/avatars/s2"}, "issue_url": "https://forge.example.com/studio/game/issues/3"},
				{"id": 13, "body": "on a pull request", "user": map[string]string{"login": "sam"}, "issue_url": "https://forge.example.com/studio/game/pulls/5"},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/repos/studio/game/issues":
			var req map[string]any
			json.NewDecoder(r.Body).Decode(&req)
			if req["title"] != "add dash" {
				t.Errorf("created title = %v", req["title"])
			}
			json.NewEncoder(w).Encode(map[string]any{"number": 7, "title": "add dash", "state": "open"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/repos/studio/game/issues/3":
			json.NewEncoder(w).Encode(map[string]any{"number": 3, "title": "snappier jump", "state": "open", "pull_request": nil, "assignees": []map[string]string{{"login": "sam"}}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/repos/studio/game/issues/5":
			json.NewEncoder(w).Encode(map[string]any{"number": 5, "title": "a pull request", "state": "open", "pull_request": map[string]any{}})
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/repos/studio/game/issues/3":
			var patch map[string]any
			json.NewDecoder(r.Body).Decode(&patch)
			patched = append(patched, patch)
			json.NewEncoder(w).Encode(map[string]any{"number": 3, "state": "closed"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/repos/studio/game/issues/3/comments":
			var req map[string]string
			json.NewDecoder(r.Body).Decode(&req)
			commented = req["body"]
			json.NewEncoder(w).Encode(map[string]any{"id": 1})
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfg := &config.Config{
		Name:      "Sam",
		ForgeURL:  srv.URL,
		RepoURL:   "https://forge.example.com/studio/game.git",
		Token:     "secret",
		ForgeUser: "sam",
	}

	list, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("tasks = %+v, want 2 (pull request skipped)", list)
	}
	if list[0].ID != "3" || len(list[0].Assigned) != 1 || list[0].Assigned[0].Login != "sam" || !Done(list[1]) {
		t.Fatalf("tasks = %+v", list)
	}
	if c := list[0].Comments; len(c) != 2 || c[0] != (Comment{By: "sam-2", Name: "Sam", Avatar: "https://forge.example.com/avatars/s2", Text: "gate it behind a perk"}) || c[1].By != "alex" {
		t.Fatalf("comments on #3 = %+v", c)
	}
	if len(list[1].Comments) != 0 {
		t.Fatalf("comments on #6 = %+v", list[1].Comments)
	}
	if me := Me(cfg); me != "sam" {
		t.Fatalf("Me = %q, want the forge login", me)
	}
	if me := Me(&config.Config{Name: "Sam"}); me != "Sam" {
		t.Fatalf("Me without a forge = %q", me)
	}

	one, err := Get(cfg, "3")
	if err != nil || one.Title != "snappier jump" || len(one.Assigned) != 1 || one.Assigned[0].Login != "sam" || one.Comments != nil {
		t.Fatalf("Get = %+v, %v", one, err)
	}
	if one, err = GetWithComments(cfg, "3"); err != nil || len(one.Comments) != 2 || one.Comments[0].By != "sam-2" {
		t.Fatalf("GetWithComments = %+v, %v", one, err)
	}
	if _, err := Get(cfg, "5"); err == nil {
		t.Fatal("Get returned a pull request as a task")
	}
	if _, err := Get(cfg, "x"); err == nil {
		t.Fatal("Get accepted a bad id")
	}

	if _, err := Create(cfg, "add dash", "A quick burst forward.", "Sam"); err != nil {
		t.Fatal(err)
	}

	// sam is on #3 already: adding is a no-op, removing empties the list
	if err := Assign(cfg, "3", true); err != nil || len(patched) != 0 {
		t.Fatalf("assigning again: %v, patches %+v", err, patched)
	}
	if err := Assign(cfg, "3", false); err != nil {
		t.Fatal(err)
	}
	if len(patched) != 1 {
		t.Fatalf("unassign patch = %+v", patched)
	}
	if a, ok := patched[0]["assignees"].([]any); !ok || len(a) != 0 {
		t.Fatalf("unassign patch = %+v", patched)
	}

	if err := Complete(cfg, "3", "done: raised velocity"); err != nil {
		t.Fatal(err)
	}
	if commented != "done: raised velocity" {
		t.Fatalf("comment = %q", commented)
	}
	if len(patched) != 2 || patched[1]["state"] != "closed" {
		t.Fatalf("close patch = %+v", patched)
	}
}

// Assigning yourself keeps everyone else on the task.
func TestAssignKeepsOthers(t *testing.T) {
	var patched []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/repos/studio/game/issues/9" && r.Method == http.MethodGet:
			json.NewEncoder(w).Encode(map[string]any{"number": 9, "assignees": []map[string]string{{"login": "alex"}}})
		case r.URL.Path == "/api/v1/repos/studio/game/issues/9" && r.Method == http.MethodPatch:
			var patch map[string]any
			json.NewDecoder(r.Body).Decode(&patch)
			patched = append(patched, patch)
			json.NewEncoder(w).Encode(map[string]any{"number": 9})
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()

	cfg := &config.Config{
		ForgeURL:  srv.URL,
		RepoURL:   "https://forge.example.com/studio/game.git",
		Token:     "secret",
		ForgeUser: "sam",
	}
	if err := Assign(cfg, "9", true); err != nil {
		t.Fatal(err)
	}
	if len(patched) != 1 {
		t.Fatalf("patches = %+v", patched)
	}
	if a, _ := patched[0]["assignees"].([]any); len(a) != 2 || a[0] != "alex" || a[1] != "sam" {
		t.Fatalf("assignees = %v, want alex and sam", patched[0]["assignees"])
	}
	// not on it: removing changes nothing
	if err := Assign(cfg, "9", false); err != nil || len(patched) != 1 {
		t.Fatalf("removing when not assigned: %v, patches %+v", err, patched)
	}
}

// A game that is not on the studio server has an empty board, and changes
// to it say why they can't be made.
func TestNoBoard(t *testing.T) {
	cfg := &config.Config{Name: "Sam", ForgeURL: "http://127.0.0.1:1", Token: "secret"} // no RepoURL
	list, err := Load(cfg)
	if err != nil || list == nil || len(list) != 0 {
		t.Fatalf("Load = %+v, %v; want an empty list", list, err)
	}
	if _, err := Create(cfg, "add dash", "A quick burst forward.", "Sam"); !errors.Is(err, ErrNoBoard) {
		t.Errorf("Create: %v", err)
	}
	if err := Assign(cfg, "3", true); !errors.Is(err, ErrNoBoard) {
		t.Errorf("Assign: %v", err)
	}
	if err := Complete(cfg, "3", ""); !errors.Is(err, ErrNoBoard) {
		t.Errorf("Complete: %v", err)
	}
	if err := AddComment(cfg, "3", "hi"); !errors.Is(err, ErrNoBoard) {
		t.Errorf("AddComment: %v", err)
	}
	if _, err := Get(cfg, "3"); !errors.Is(err, ErrNoBoard) {
		t.Errorf("Get: %v", err)
	}
}
