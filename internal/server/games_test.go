package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeGames is the forge for game settings: one game per repository name.
type fakeGames struct {
	fakeAuth
	repos map[string]*GameRepo
	edits []GameEdit
}

func (f *fakeGames) EditGame(ctx context.Context, repo string, e GameEdit) (*GameRepo, error) {
	r, ok := f.repos[repo]
	if !ok {
		return nil, ErrNoGame
	}
	f.edits = append(f.edits, e)
	if e.Name != nil {
		if _, taken := f.repos[*e.Name]; taken {
			return nil, ErrGameExists
		}
		delete(f.repos, repo)
		r.Name = *e.Name
		r.CloneURL = "https://forge.test/studio/" + *e.Name + ".git"
		f.repos[*e.Name] = r
	}
	if e.Description != nil {
		r.Description = *e.Description
	}
	if e.Archived != nil {
		r.Archived = *e.Archived
	}
	out := *r
	return &out, nil
}

func newGamesRig(t *testing.T) (http.Handler, *fakeGames) {
	t.Helper()
	fg := &fakeGames{
		fakeAuth: fakeAuth{"tok-sam": "sam"},
		repos: map[string]*GameRepo{
			"pong":  {Name: "pong", CloneURL: "https://forge.test/studio/pong.git"},
			"chess": {Name: "chess", CloneURL: "https://forge.test/studio/chess.git"},
		},
	}
	s, _, _ := newTestServer(t, nil)
	s.Games = NewGames(fg)
	return s.Handler(), fg
}

func patchGame(t *testing.T, h http.Handler, repo, token, body string) (int, GameRepo, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPatch, "/api/games/"+repo, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "token "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out GameRepo
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out, rec.Body.String()
}

func TestGameSettingsNeedAMember(t *testing.T) {
	h, fg := newGamesRig(t)
	for _, tok := range []string{"", "tok-stranger"} {
		if code, _, _ := patchGame(t, h, "pong", tok, `{"description":"x"}`); code != http.StatusUnauthorized {
			t.Fatalf("token %q: status %d", tok, code)
		}
	}
	if len(fg.edits) != 0 {
		t.Fatal("a stranger changed a game")
	}
}

func TestRenameGame(t *testing.T) {
	h, _ := newGamesRig(t)
	code, out, body := patchGame(t, h, "pong", "tok-sam", `{"name":"space_pong","description":"  Pong,\n in space  "}`)
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, body)
	}
	if out.Name != "space_pong" || out.CloneURL != "https://forge.test/studio/space_pong.git" || out.Description != "Pong, in space" {
		t.Fatalf("got %+v", out)
	}
}

func TestRenameGameRefusals(t *testing.T) {
	h, fg := newGamesRig(t)
	cases := []struct {
		repo, body string
		code       int
	}{
		{"pong", `{"name":"chess"}`, http.StatusConflict},
		{"nope", `{"description":"x"}`, http.StatusNotFound},
		{"pong", `{"name":"../admin"}`, http.StatusBadRequest},
		{"pong", `{"name":"pong.git"}`, http.StatusBadRequest},
		{"pong", `{"name":""}`, http.StatusBadRequest},
		{"pong", `{}`, http.StatusBadRequest},
		{"pong", `{"description":"` + strings.Repeat("x", maxGameDescription+1) + `"}`, http.StatusBadRequest},
		{".hidden", `{"description":"x"}`, http.StatusBadRequest},
	}
	for _, c := range cases {
		if code, _, body := patchGame(t, h, c.repo, "tok-sam", c.body); code != c.code {
			t.Errorf("%s %s: status %d, want %d (%s)", c.repo, c.body, code, c.code, body)
		}
	}
	if fg.repos["pong"] == nil || fg.repos["chess"] == nil {
		t.Fatal("a refused rename went through")
	}
}

func TestArchiveGame(t *testing.T) {
	h, fg := newGamesRig(t)
	if code, out, body := patchGame(t, h, "pong", "tok-sam", `{"archived":true}`); code != http.StatusOK || !out.Archived {
		t.Fatalf("archive: %d %s", code, body)
	}
	if code, out, _ := patchGame(t, h, "pong", "tok-sam", `{"archived":false}`); code != http.StatusOK || out.Archived {
		t.Fatalf("restore: %d", code)
	}
	if len(fg.edits) != 2 || fg.edits[0].Name != nil || fg.edits[0].Description != nil {
		t.Fatalf("edits = %+v", fg.edits)
	}
}

// Without game settings switched on, the route is not there.
func TestGameSettingsOff(t *testing.T) {
	s, _, _ := newTestServer(t, nil)
	req := httptest.NewRequest(http.MethodPatch, "/api/games/pong", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestForgejoEditGame(t *testing.T) {
	var got map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token admin" {
			t.Errorf("auth %q", r.Header.Get("Authorization"))
		}
		switch r.Method + " " + r.URL.Path {
		case "PATCH /api/v1/repos/studio/pong":
			json.NewDecoder(r.Body).Decode(&got)
			if got["name"] == "chess" {
				w.WriteHeader(http.StatusUnprocessableEntity)
				w.Write([]byte(`{"message":"repository with the same name already exists"}`))
				return
			}
			w.Write([]byte(`{"name":"space_pong","clone_url":"https://forge.test/studio/space_pong.git","description":"d","archived":false}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	f := NewForgejo(ts.URL, "admin", "studio")

	name := "space_pong"
	out, err := f.EditGame(context.Background(), "pong", GameEdit{Name: &name})
	if err != nil || out.Name != "space_pong" || out.CloneURL == "" {
		t.Fatalf("rename: %+v, %v", out, err)
	}
	if len(got) != 1 || got["name"] != "space_pong" {
		t.Fatalf("sent %v: only the name should change", got)
	}

	taken := "chess"
	if _, err := f.EditGame(context.Background(), "pong", GameEdit{Name: &taken}); err != ErrGameExists {
		t.Fatalf("taken name: %v", err)
	}
	desc := "x"
	if _, err := f.EditGame(context.Background(), "nope", GameEdit{Description: &desc}); err != ErrNoGame {
		t.Fatalf("missing game: %v", err)
	}
}
