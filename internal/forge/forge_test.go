package forge

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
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
		// Forgejo answers a successful merge with 200 and no body.
		w.WriteHeader(http.StatusOK)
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

// pageOf serves page (1-based, from the request) of n items of size limit.
func pageOf(r *http.Request, n int) (from, to int) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if limit <= 0 {
		limit = 50
	}
	if page <= 0 {
		page = 1
	}
	from = (page - 1) * limit
	to = from + limit
	if from > n {
		from = n
	}
	if to > n {
		to = n
	}
	return from, to
}

func TestListIssuesPages(t *testing.T) {
	const n = 73
	var pages []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/repos/studio/mygame/issues" || r.URL.Query().Get("state") != "all" {
			t.Errorf("request = %s", r.URL)
		}
		pages = append(pages, r.URL.Query().Get("page"))
		from, to := pageOf(r, n)
		out := []Issue{}
		for i := from; i < to; i++ {
			out = append(out, Issue{Number: i + 1, Title: fmt.Sprintf("task %d", i+1)})
		}
		json.NewEncoder(w).Encode(out)
	}))
	defer srv.Close()

	issues, err := New(srv.URL, "secret").ListIssues("studio", "mygame")
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != n || issues[0].Number != 1 || issues[n-1].Number != n {
		t.Fatalf("got %d issues", len(issues))
	}
	if strings.Join(pages, ",") != "1,2" {
		t.Fatalf("pages fetched = %v", pages)
	}
}

// commentServer serves n repo comments with IDs 1..n, oldest first like
// Forgejo, and X-Total-Count when withTotal is set.
func commentServer(t *testing.T, n int, withTotal bool, pages *[]string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/repos/studio/mygame/issues/comments" {
			t.Errorf("path = %q", r.URL.Path)
		}
		*pages = append(*pages, r.URL.Query().Get("page"))
		from, to := pageOf(r, n)
		out := []IssueComment{}
		for i := from; i < to; i++ {
			out = append(out, IssueComment{ID: int64(i + 1), IssueURL: "https://forge/studio/mygame/issues/1"})
		}
		if withTotal {
			w.Header().Set("X-Total-Count", strconv.Itoa(n))
		}
		json.NewEncoder(w).Encode(out)
	}))
}

func TestListRepoCommentsKeepsNewest(t *testing.T) {
	for _, withTotal := range []bool{true, false} {
		var pages []string
		srv := commentServer(t, 230, withTotal, &pages)
		got, err := New(srv.URL, "secret").ListRepoComments("studio", "mygame", 2)
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 100 || got[0].ID != 131 || got[99].ID != 230 {
			t.Fatalf("withTotal=%v: got %d comments, first %d, last %d", withTotal, len(got), got[0].ID, got[len(got)-1].ID)
		}
		for i := 1; i < len(got); i++ {
			if got[i].ID <= got[i-1].ID {
				t.Fatalf("withTotal=%v: not sorted ascending at %d", withTotal, i)
			}
		}
		if withTotal && strings.Join(pages, ",") != "1,3,4,5" {
			t.Fatalf("pages fetched = %v, want 1 then the last three", pages)
		}
	}
}

func TestListRepoCommentsFew(t *testing.T) {
	var pages []string
	srv := commentServer(t, 70, true, &pages)
	defer srv.Close()
	got, err := New(srv.URL, "secret").ListRepoComments("studio", "mygame", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 70 || got[0].ID != 1 || got[69].ID != 70 {
		t.Fatalf("got %d comments", len(got))
	}
	if strings.Join(pages, ",") != "1,2" {
		t.Fatalf("pages fetched = %v", pages)
	}
}

func TestPathsAreEscaped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/api/v1/repos/my%20studio/a%3Fb/issues/4" {
			t.Errorf("path = %q", r.URL.EscapedPath())
		}
		json.NewEncoder(w).Encode(Issue{Number: 4})
	}))
	defer srv.Close()
	if _, err := New(srv.URL, "secret").GetIssue("my studio", "a?b", 4); err != nil {
		t.Fatal(err)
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

// A new pull request is still being checked; the merge waits for it.
func TestMergePRWaitsForTheConflictCheck(t *testing.T) {
	old := mergeRetryWait
	mergeRetryWait = time.Millisecond
	t.Cleanup(func() { mergeRetryWait = old })

	tries := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tries++
		if tries < 3 {
			w.WriteHeader(http.StatusMethodNotAllowed)
			json.NewEncoder(w).Encode(map[string]string{"message": "Please try again later"})
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	if err := New(srv.URL, "secret").MergePR("studio", "mygame", 7); err != nil || tries != 3 {
		t.Fatalf("err = %v after %d tries", err, tries)
	}
}

// A real refusal is not retried.
func TestMergePRConflictIsNotRetried(t *testing.T) {
	tries := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tries++
		w.WriteHeader(http.StatusMethodNotAllowed)
		json.NewEncoder(w).Encode(map[string]string{"message": "merge conflicts"})
	}))
	defer srv.Close()

	if err := New(srv.URL, "secret").MergePR("studio", "mygame", 7); err == nil || tries != 1 {
		t.Fatalf("err = %v after %d tries", err, tries)
	}
}
