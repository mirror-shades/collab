package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"collab/internal/config"
	"collab/internal/game"
)

func TestFolderName(t *testing.T) {
	for in, want := range map[string]string{
		"My Cool Game":    "my_cool_game",
		"  space--race! ": "space_race",
		"!!!":             "",
	} {
		if got := folderName(in); got != want {
			t.Errorf("folderName(%q) = %q, want %q", in, got, want)
		}
	}
}

// fakeStudio is a forge with one org, "studio", whose repositories are
// bare git repos in a temp folder, so clone and push really work.
func fakeStudio(t *testing.T) (forgeURL, bareDir string) {
	t.Helper()
	bareDir = t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/orgs/studio/repos":
			var body struct {
				Name string `json:"name"`
			}
			json.NewDecoder(r.Body).Decode(&body)
			bare := filepath.Join(bareDir, body.Name+".git")
			if err := game.GitRun("", "init", "-q", "--bare", "-b", "main", bare); err != nil {
				t.Error(err)
			}
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(map[string]string{"name": body.Name, "clone_url": bare})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/orgs/studio/repos":
			repos := []map[string]string{}
			if page := r.URL.Query().Get("page"); page == "" || page == "1" {
				matches, _ := filepath.Glob(filepath.Join(bareDir, "*.git"))
				for _, m := range matches {
					repos = append(repos, map[string]string{"name": strings.TrimSuffix(filepath.Base(m), ".git"), "clone_url": m})
				}
			}
			json.NewEncoder(w).Encode(repos)
		default:
			http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL, bareDir
}

func TestNewGameNeedsTheStudio(t *testing.T) {
	t.Setenv("COLLAB_CONFIG_DIR", t.TempDir())
	if err := (&config.Config{DevDir: t.TempDir()}).Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := (&App{}).NewGame("Space Race", "Race rockets around a planet.", "2d"); err == nil {
		t.Fatal("a game without joining the studio server should be refused")
	}
}

func TestNewGame(t *testing.T) {
	forgeURL, bareDir := fakeStudio(t)
	dev := t.TempDir()
	t.Setenv("COLLAB_CONFIG_DIR", t.TempDir())
	cfg := &config.Config{Name: "Sam", ForgeUser: "sam", DevDir: dev, ForgeURL: forgeURL, Token: "tok", Org: "studio"}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}

	app := &App{}
	p, err := app.NewGame("Space Race", "Race rockets around a planet.", "2d")
	if err != nil {
		t.Fatal(err)
	}
	if p.Dir != filepath.Join(dev, "space_race") || p.CloneURL == "" {
		t.Fatalf("project = %+v", p)
	}
	for _, f := range []string{"AGENTS.md", ".gitignore"} {
		if _, err := os.Stat(filepath.Join(p.Dir, f)); err != nil {
			t.Errorf("missing %s", f)
		}
	}
	// the starter files reached the server
	if out, err := game.GitOut(filepath.Join(bareDir, "space_race.git"), "log", "--oneline", "--all"); err != nil || out == "" {
		t.Fatalf("nothing pushed: %q %v", out, err)
	}
	if _, err := app.NewGame("Space Race", "Race rockets around a planet.", "2d"); err == nil {
		t.Error("second NewGame into a non-empty folder should fail")
	}
}

// A submission is described by its commits, whatever tasks they belong to.
func TestSuggestSubmit(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	gitIn(t, dir, "config", "user.name", "Sam")
	gitIn(t, dir, "config", "user.email", "sam@collab.local")
	commit := func(file, msg string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(msg), 0o644); err != nil {
			t.Fatal(err)
		}
		gitIn(t, dir, "add", file)
		gitIn(t, dir, "commit", "-q", "-m", msg)
	}
	commit("a.txt", "start")
	gitIn(t, dir, "switch", "-q", "-c", "work/paddle")
	if u := unsent(dir); len(u) != 0 {
		t.Errorf("a fresh branch has nothing to send, got %q", u) // SUBMIT greys out
	}

	if title, body := suggestSubmit("work/paddle", unsent(dir)); title != "work/paddle" || body != "" {
		t.Errorf("no commits: %q, %q", title, body)
	}
	commit("b.txt", "fix(paddle): shorter collision box")
	if title, body := suggestSubmit("work/paddle", unsent(dir)); title != "fix(paddle): shorter collision box" || body != "" {
		t.Errorf("one commit: %q, %q", title, body)
	}
	commit("c.txt", "feat(ball): second ball")
	title, body := suggestSubmit("work/paddle", unsent(dir))
	if title != "work/paddle" || body != "- fix(paddle): shorter collision box\n- feat(ball): second ball" {
		t.Errorf("two commits: %q, %q", title, body)
	}
}
