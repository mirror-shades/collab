package tasks

import (
	"encoding/json"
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
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/repos/studio/game/issues":
			var req map[string]any
			json.NewDecoder(r.Body).Decode(&req)
			if req["title"] != "add dash" {
				t.Errorf("created title = %v", req["title"])
			}
			json.NewEncoder(w).Encode(map[string]any{"number": 7, "title": "add dash", "state": "open"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/repos/studio/game/issues/3":
			json.NewEncoder(w).Encode(map[string]any{"number": 3, "assignees": []map[string]string{{"login": "sam"}}})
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
	if list[0].ID != "3" || list[0].ClaimedBy != "sam" || !Done(list[1]) {
		t.Fatalf("tasks = %+v", list)
	}

	if _, err := Create(cfg, "add dash", "Sam"); err != nil {
		t.Fatal(err)
	}

	if err := Claim(cfg, "3", "Sam"); err != nil {
		t.Fatal(err)
	}
	if len(patched) != 1 || patched[0]["assignees"] == nil {
		t.Fatalf("assign patch = %+v", patched)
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

func TestClaimRejectsOtherAssignee(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/repos/studio/game/issues/9":
			json.NewEncoder(w).Encode(map[string]any{"number": 9, "assignees": []map[string]string{{"login": "alex"}}})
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
	if err := Claim(cfg, "9", "Sam"); err == nil {
		t.Fatal("expected a claim conflict")
	}
}
