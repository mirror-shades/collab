package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"collab/internal/config"
	"collab/internal/game"
)

// Joining a server, then listing games: the ones already downloaded show
// their folder, the rest show as on the server only.
func TestJoinServerListsEveryGame(t *testing.T) {
	cfgDir, dev, tmp := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("COLLAB_CONFIG_DIR", cfgDir)
	// keep git away from the real global config and credential store
	global := filepath.Join(tmp, "gitconfig")
	os.WriteFile(global, []byte("[credential]\n\thelper = store --file="+filepath.ToSlash(filepath.Join(tmp, "creds"))+"\n"), 0o644)
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	var forgeURL string
	forgeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/orgs/studio/repos" || r.Header.Get("Authorization") != "token tok" {
			t.Errorf("forge got %s %s", r.Method, r.URL)
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode([]map[string]any{
			{"name": "space_race", "description": "Space Race", "clone_url": forgeURL + "/studio/space_race.git"},
			{"name": "pong", "clone_url": forgeURL + "/studio/pong.git"},
		})
	}))
	defer forgeSrv.Close()
	forgeURL = forgeSrv.URL

	joinSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{
			"user": "sam", "token": "tok", "forge_url": forgeURL, "org": "studio",
		})
	}))
	defer joinSrv.Close()

	if err := (&config.Config{DevDir: dev, Harness: "claude"}).Save(); err != nil {
		t.Fatal(err)
	}
	// pong is already downloaded: a repo whose origin is the forge
	pong := filepath.Join(dev, "pong")
	gitIn(t, dev, "init", "-q", "-b", "main", pong)
	gitIn(t, pong, "remote", "add", "origin", forgeURL+"/studio/pong.git")

	app := &App{}
	if lib, _ := app.Projects(); lib.Joined {
		t.Fatal("joined before joining")
	}
	if err := app.JoinServer(joinSrv.URL+"/join/abc", "Sam"); err != nil {
		t.Fatal(err)
	}
	lib, err := app.Projects()
	if err != nil {
		t.Fatal(err)
	}
	if !lib.Joined || lib.Problem != "" || len(lib.Games) != 2 {
		t.Fatalf("library = %+v", lib)
	}
	p, s := lib.Games[0], lib.Games[1]
	if p.Name != "Pong" || p.Dir != pong || p.CloneURL == "" {
		t.Errorf("pong = %+v", p)
	}
	if s.Name != "Space Race" || s.Dir != "" || s.CloneURL != forgeURL+"/studio/space_race.git" {
		t.Errorf("space race = %+v", s)
	}

	// opening pong points the task board at its repository
	if err := app.OpenProject(pong); err != nil {
		t.Fatal(err)
	}
	if got := app.snapshot().RepoURL; got != forgeURL+"/studio/pong.git" {
		t.Errorf("repo = %q", got)
	}
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	if err := game.GitRun(dir, args...); err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
}
