package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"collab/internal/config"
	"collab/internal/game"
)

func TestSetGodotApp(t *testing.T) {
	const made = "; Engine configuration file.\n\nconfig_version=5\n\n[application]\n\n" +
		"config/name=\"Pong\"\nconfig/description=\"Bats and a ball.\"\nrun/main_scene=\"res://main.tscn\"\n\n" +
		"[rendering]\n\nconfig/name=\"not this one\"\n"
	cases := []struct {
		name, in, title, desc, want string
	}{
		{"both change", made, "Space Pong", "Bats, a ball, \"space\".",
			"; Engine configuration file.\n\nconfig_version=5\n\n[application]\n\n" +
				"config/name=\"Space Pong\"\nconfig/description=\"Bats, a ball, \\\"space\\\".\"\nrun/main_scene=\"res://main.tscn\"\n\n" +
				"[rendering]\n\nconfig/name=\"not this one\"\n"},
		{"description taken out", made, "Pong", "",
			"; Engine configuration file.\n\nconfig_version=5\n\n[application]\n\n" +
				"config/name=\"Pong\"\nrun/main_scene=\"res://main.tscn\"\n\n" +
				"[rendering]\n\nconfig/name=\"not this one\"\n"},
		{"description added", "[application]\n\nconfig/name=\"Pong\"\nrun/main_scene=\"res://main.tscn\"\n", "Pong", "New.",
			"[application]\n\nconfig/name=\"Pong\"\nconfig/description=\"New.\"\nrun/main_scene=\"res://main.tscn\"\n"},
		{"no name yet", "[application]\n\nrun/main_scene=\"res://main.tscn\"\n", "Pong", "",
			"[application]\n\nconfig/name=\"Pong\"\nrun/main_scene=\"res://main.tscn\"\n"},
		{"no section", "config_version=5\n", "Pong", "Bats.",
			"config_version=5\n\n[application]\n\nconfig/name=\"Pong\"\nconfig/description=\"Bats.\"\n"},
		{"windows line ends", "[application]\r\n\r\nconfig/name=\"Pong\"\r\n", "Space Pong", "",
			"[application]\r\n\r\nconfig/name=\"Space Pong\"\r\n"},
	}
	for _, c := range cases {
		if got := string(setGodotApp([]byte(c.in), c.title, c.desc)); got != c.want {
			t.Errorf("%s:\ngot  %q\nwant %q", c.name, got, c.want)
		}
	}
	if got := godotValue([]byte(cases[0].want), "config/description"); got != `Bats, a ball, "space".` {
		t.Errorf("reading it back: %q", got)
	}
}

func TestRetitleDoc(t *testing.T) {
	doc := "Intro line\n\n# Pong\r\n\nA 2D game. Bats and a ball.\n\n# Notes\n"
	got := string(retitleDoc([]byte(doc), "Space Pong", "Bats and a ball.", "Bats and a ball, in space."))
	want := "Intro line\n\n# Space Pong\r\n\nA 2D game. Bats and a ball, in space.\n\n# Notes\n"
	if got != want {
		t.Fatalf("got %q", got)
	}
	if got := string(retitleDoc([]byte("no heading\n"), "X", "", "")); got != "no heading\n" {
		t.Fatalf("without a heading: %q", got)
	}
}

// settingsStudio is the forge and collab-server in one: repositories by
// name with project.godot and GAME.md on main, renames that leave the old
// name answering, and a record of what was committed.
type settingsStudio struct {
	mu       sync.Mutex
	url      string
	repos    map[string]map[string]any // name -> repository
	renamed  map[string]string         // old name -> new
	files    map[string]string         // path -> content on main
	commits  []map[string]any
	edits    []map[string]any
	sawToken bool
}

func newSettingsStudio(t *testing.T) *settingsStudio {
	t.Helper()
	s := &settingsStudio{
		repos:   map[string]map[string]any{},
		renamed: map[string]string{},
		files: map[string]string{
			"project.godot": "[application]\n\nconfig/name=\"Pong\"\nconfig/description=\"Bats and a ball.\"\n",
			"GAME.md":       "# Pong\n\nA 2D game. Bats and a ball.\n",
		},
	}
	srv := httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(srv.Close)
	s.url = srv.URL
	s.add("pong", "Bats and a ball.")
	return s
}

func (s *settingsStudio) add(name, description string) map[string]any {
	r := map[string]any{"name": name, "description": description, "clone_url": s.url + "/studio/" + name + ".git", "archived": false}
	s.repos[name] = r
	return r
}

func (s *settingsStudio) find(name string) map[string]any {
	if n, ok := s.renamed[name]; ok {
		name = n
	}
	return s.repos[name]
}

func (s *settingsStudio) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Header.Get("Authorization") == "token tok" {
		s.sawToken = true
	}
	var body map[string]any
	json.NewDecoder(r.Body).Decode(&body)
	notFound := func() { http.Error(w, `{"message":"not found"}`, http.StatusNotFound) }
	path := r.URL.Path

	switch {
	case r.Method == http.MethodGet && path == "/api/v1/orgs/studio/repos":
		list := []map[string]any{}
		if p := r.URL.Query().Get("page"); p == "" || p == "1" {
			for _, repo := range s.repos {
				list = append(list, repo)
			}
		}
		json.NewEncoder(w).Encode(list)
	case r.Method == http.MethodPatch && strings.HasPrefix(path, "/api/games/"):
		repo := s.find(strings.TrimPrefix(path, "/api/games/"))
		if repo == nil {
			http.Error(w, `{"error":"no such game"}`, http.StatusNotFound)
			return
		}
		s.edits = append(s.edits, body)
		if n, ok := body["name"].(string); ok {
			old := repo["name"].(string)
			delete(s.repos, old)
			s.renamed[old] = n
			repo = s.add(n, repo["description"].(string))
		}
		for _, k := range []string{"description", "archived"} {
			if v, ok := body[k]; ok {
				repo[k] = v
			}
		}
		json.NewEncoder(w).Encode(repo)
	case strings.HasPrefix(path, "/api/v1/repos/studio/"):
		rest := strings.TrimPrefix(path, "/api/v1/repos/studio/")
		name, sub, _ := strings.Cut(rest, "/")
		repo := s.find(name)
		switch {
		case repo == nil:
			notFound()
		case sub == "" && r.Method == http.MethodGet:
			json.NewEncoder(w).Encode(repo)
		case strings.HasPrefix(sub, "contents/") && r.Method == http.MethodGet:
			content, ok := s.files[strings.TrimPrefix(sub, "contents/")]
			if !ok {
				notFound()
				return
			}
			json.NewEncoder(w).Encode(map[string]string{
				"type": "file", "encoding": "base64", "sha": "sha-" + sub,
				"content": base64.StdEncoding.EncodeToString([]byte(content)),
			})
		case sub == "contents" && r.Method == http.MethodPost:
			if name != repo["name"] {
				http.Error(w, `{"message":"use the new name"}`, http.StatusBadRequest)
				return
			}
			s.commits = append(s.commits, body)
			for _, f := range body["files"].([]any) {
				f := f.(map[string]any)
				b, _ := base64.StdEncoding.DecodeString(f["content"].(string))
				s.files[f["path"].(string)] = string(b)
			}
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{}`))
		default:
			notFound()
		}
	default:
		notFound()
	}
}

// settingsApp has joined the studio and has pong downloaded and open.
func settingsApp(t *testing.T, s *settingsStudio) (*App, string) {
	t.Helper()
	dev := t.TempDir()
	dir := filepath.Join(dev, "pong")
	gitIn(t, dev, "init", "-q", "-b", "main", dir)
	gitIn(t, dir, "remote", "add", "origin", s.url+"/studio/pong.git")
	t.Setenv("COLLAB_CONFIG_DIR", t.TempDir())
	cfg := &config.Config{Name: "Sam", ForgeUser: "sam", DevDir: dev, ForgeURL: s.url, ServerURL: s.url,
		Token: "tok", Org: "studio", GameDir: dir}
	game.SyncRepo(cfg)
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	return &App{}, dir
}

func TestGameSettingsRename(t *testing.T) {
	s := newSettingsStudio(t)
	app, dir := settingsApp(t, s)

	got, err := app.GameSettings()
	if err != nil || got.Name != "Pong" || got.Description != "Bats and a ball." || got.Repo != "pong" || got.Offline {
		t.Fatalf("settings = %+v, %v", got, err)
	}

	msg, err := app.SaveGameSettings("  Space   Pong ", "Bats and a ball, in space.")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(msg, "Saved for everyone.") {
		t.Errorf("message %q", msg)
	}
	if len(s.edits) != 1 || s.edits[0]["name"] != "space_pong" || s.edits[0]["description"] != "Bats and a ball, in space." {
		t.Fatalf("edits = %v", s.edits)
	}
	if len(s.commits) != 1 || s.commits[0]["message"] != "Rename the game to Space Pong" || s.commits[0]["branch"] != "main" {
		t.Fatalf("commits = %v", s.commits)
	}
	if !strings.Contains(s.files["project.godot"], `config/name="Space Pong"`) ||
		!strings.Contains(s.files["project.godot"], `config/description="Bats and a ball, in space."`) {
		t.Errorf("project.godot:\n%s", s.files["project.godot"])
	}
	if s.files["GAME.md"] != "# Space Pong\n\nA 2D game. Bats and a ball, in space.\n" {
		t.Errorf("GAME.md:\n%s", s.files["GAME.md"])
	}
	// this copy points at the new name, folder and all left as they were
	want := s.url + "/studio/space_pong.git"
	if u := game.RemoteURL(dir); u != want {
		t.Errorf("origin = %q", u)
	}
	if u := app.snapshot().RepoURL; u != want {
		t.Errorf("task board repository = %q", u)
	}

	// saving again changes nothing
	if msg, err := app.SaveGameSettings("Space Pong", "Bats and a ball, in space."); err != nil || msg != "Nothing changed." {
		t.Errorf("again: %q %v", msg, err)
	}
	if !s.sawToken {
		t.Error("the member's token was never sent")
	}
}

func TestGameSettingsDescriptionOnly(t *testing.T) {
	s := newSettingsStudio(t)
	app, dir := settingsApp(t, s)
	if _, err := app.SaveGameSettings("Pong", "Two bats."); err != nil {
		t.Fatal(err)
	}
	if len(s.edits) != 1 || s.edits[0]["name"] != nil {
		t.Fatalf("edits = %v", s.edits)
	}
	if len(s.commits) != 1 || s.commits[0]["message"] != "Describe the game" {
		t.Fatalf("commits = %v", s.commits)
	}
	if u := game.RemoteURL(dir); u != s.url+"/studio/pong.git" {
		t.Errorf("origin moved: %q", u)
	}
}

func TestGameSettingsRefusals(t *testing.T) {
	s := newSettingsStudio(t)
	s.add("chess", "")
	app, _ := settingsApp(t, s)
	for _, name := range []string{"", "   ", "!!!"} {
		if _, err := app.SaveGameSettings(name, ""); err == nil {
			t.Errorf("name %q was accepted", name)
		}
	}
	if len(s.edits)+len(s.commits) != 0 {
		t.Fatal("a refused name reached the server")
	}
}

// Someone else renamed a game: the games list still shows this computer's
// copy once, and the copy now points at the new name. Archived games are
// listed apart.
func TestProjectsFollowRenameAndArchive(t *testing.T) {
	s := newSettingsStudio(t)
	app, dir := settingsApp(t, s)
	s.add("chess", "")["archived"] = true
	s.add("tetris", "Blocks.")

	if _, err := app.SaveGameSettings("Space Pong", "Bats and a ball."); err != nil {
		t.Fatal(err)
	}
	// as if another computer had renamed it: this copy still has the old name
	gitIn(t, dir, "remote", "set-url", "origin", s.url+"/studio/pong.git")

	lib, err := app.Projects()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range lib.Games {
		names = append(names, p.Name)
	}
	if strings.Join(names, ",") != "Pong,Tetris" { // the copy's project.godot is not updated by the list
		t.Errorf("games = %v", names)
	}
	if lib.Games[0].Dir != dir || lib.Games[0].CloneURL != s.url+"/studio/space_pong.git" {
		t.Errorf("the copy = %+v", lib.Games[0])
	}
	if u := game.RemoteURL(dir); u != s.url+"/studio/space_pong.git" {
		t.Errorf("origin = %q", u)
	}
	if len(lib.Archived) != 1 || lib.Archived[0].Name != "Chess" {
		t.Errorf("archived = %+v", lib.Archived)
	}

	if err := app.RestoreGame(lib.Archived[0].CloneURL); err != nil {
		t.Fatal(err)
	}
	if err := app.ArchiveGame(); err != nil {
		t.Fatal(err)
	}
	lib, _ = app.Projects()
	if len(lib.Archived) != 1 || lib.Archived[0].Dir != dir {
		t.Errorf("after archiving the open game: %+v", lib.Archived)
	}
	if len(lib.Games) != 2 {
		t.Errorf("games = %+v", lib.Games)
	}
}
