package forge

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSplitRepoURL(t *testing.T) {
	cases := []struct {
		in          string
		owner, repo string
		wantErr     bool
	}{
		{"https://git.example.com/studio/mygame.git", "studio", "mygame", false},
		{"https://git.example.com/studio/mygame", "studio", "mygame", false},
		{"https://git.example.com/studio/mygame/", "studio", "mygame", false},
		{"https://git.example.com/mygame.git", "", "", true},
	}
	for _, c := range cases {
		owner, repo, err := SplitRepoURL(c.in)
		if (err != nil) != c.wantErr {
			t.Fatalf("%s: err = %v, wantErr %v", c.in, err, c.wantErr)
		}
		if owner != c.owner || repo != c.repo {
			t.Fatalf("%s: got (%q, %q), want (%q, %q)", c.in, owner, repo, c.owner, c.repo)
		}
	}
}

func TestCreatePR(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/repos/studio/mygame/pulls" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "token secret" {
			t.Errorf("auth = %q", r.Header.Get("Authorization"))
		}
		var req map[string]any
		json.NewDecoder(r.Body).Decode(&req)
		if req["title"] != "Better jump" || req["head"] != "feat/t1-jump" || req["base"] != "main" {
			t.Errorf("request = %v", req)
		}
		json.NewEncoder(w).Encode(PullRequest{Index: 7, Title: "Better jump", URL: "https://forge/studio/mygame/pulls/7"})
	}))
	defer srv.Close()

	pr, err := New(srv.URL, "secret").CreatePR("studio", "mygame", "Better jump", "feat/t1-jump", "main", "notes")
	if err != nil {
		t.Fatal(err)
	}
	if pr.Index != 7 || !strings.Contains(pr.URL, "/pulls/7") {
		t.Fatalf("unexpected PR: %+v", pr)
	}
}

func TestOpenPR(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/repos/studio/mygame/pulls" || r.URL.Query().Get("state") != "open" {
			t.Errorf("request = %s", r.URL)
		}
		w.Write([]byte(`[
			{"number": 3, "head": {"ref": "task/2-other"}, "base": {"ref": "main"}},
			{"number": 7, "head": {"ref": "task/1-jump"}, "base": {"ref": "main"}}
		]`))
	}))
	defer srv.Close()

	c := New(srv.URL, "secret")
	pr, err := c.OpenPR("studio", "mygame", "task/1-jump", "main")
	if err != nil || pr == nil || pr.Index != 7 {
		t.Fatalf("OpenPR = %+v, %v", pr, err)
	}
	if pr, err := c.OpenPR("studio", "mygame", "task/9-none", "main"); err != nil || pr != nil {
		t.Fatalf("OpenPR for a branch with none = %+v, %v", pr, err)
	}
}

func TestMergePR(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/repos/studio/mygame/pulls/7/merge" {
			t.Errorf("path = %q", r.URL.Path)
		}
		var req map[string]any
		json.NewDecoder(r.Body).Decode(&req)
		if req["Do"] != "merge" {
			t.Errorf("request = %v", req)
		}
		json.NewEncoder(w).Encode(map[string]any{"merged": true})
	}))
	defer srv.Close()

	if err := New(srv.URL, "secret").MergePR("studio", "mygame", 7); err != nil {
		t.Fatal(err)
	}
}

func TestMergePRConflict(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]string{"message": "merge conflicts"})
	}))
	defer srv.Close()

	err := New(srv.URL, "secret").MergePR("studio", "mygame", 7)
	if err == nil || !strings.Contains(err.Error(), "merge conflicts") {
		t.Fatalf("err = %v, want merge conflicts", err)
	}
}

func TestIssueCommentIssue(t *testing.T) {
	cases := map[string]int{
		"https://git.example.com/studio/game/issues/12":             12,
		"https://git.example.com/api/v1/repos/studio/game/issues/3": 3,
		"https://git.example.com/studio/game/pulls/5":               0,
		"https://git.example.com/studio/game/issues/x":              0,
		"": 0,
	}
	for url, want := range cases {
		if got := (IssueComment{IssueURL: url}).Issue(); got != want {
			t.Errorf("Issue(%q) = %d, want %d", url, got, want)
		}
	}
}

// A token missing a scope is swapped for a new one and the call retried.
func TestScopeErrorRefreshes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token new" {
			http.Error(w, `{"message":"token does not have at least one of required scope(s): [write:organization]"}`, http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"name":"game","clone_url":"https://forge/studio/game.git"}`))
	}))
	defer srv.Close()

	var refused []string
	Refresh = func(old string) (string, error) {
		refused = append(refused, old)
		return "new", nil
	}
	defer func() { Refresh = nil }()

	c := New(srv.URL, "old")
	if _, err := c.CreateOrgRepo("studio", "game", "Game"); err != nil {
		t.Fatal(err)
	}
	if len(refused) != 1 || refused[0] != "old" || c.Token != "new" {
		t.Fatalf("refused %v, token %q", refused, c.Token)
	}
}
