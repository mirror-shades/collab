package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"collab/internal/config"
	"collab/internal/game"
	"collab/templates"
)

// fakeBoard is a forge whose only repository, studio/game, has an issue
// tracker kept in memory: enough for the task board.
func fakeBoard(t *testing.T) (forgeURL string) {
	t.Helper()
	type comment struct {
		id    int
		issue int
		login string
		body  string
	}
	var (
		mu       sync.Mutex
		issues   []map[string]any
		comments []comment
	)
	const repo = "/api/v1/repos/studio/game/issues"
	issue := func(n int) map[string]any {
		if n < 1 || n > len(issues) {
			return nil
		}
		return issues[n-1]
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		notFound := func() { http.Error(w, `{"message":"not found"}`, http.StatusNotFound) }
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)

		rest, onRepo := strings.CutPrefix(r.URL.Path, repo)
		switch {
		case r.URL.Path == "/api/v1/user":
			json.NewEncoder(w).Encode(map[string]string{"login": "sam"})
		case !onRepo:
			notFound()
		case rest == "" && r.Method == http.MethodGet:
			json.NewEncoder(w).Encode(issues)
		case rest == "" && r.Method == http.MethodPost:
			i := map[string]any{"number": len(issues) + 1, "title": body["title"], "body": body["body"], "state": "open", "pull_request": nil}
			issues = append(issues, i)
			json.NewEncoder(w).Encode(i)
		case rest == "/comments":
			out := []map[string]any{}
			for _, c := range comments {
				out = append(out, map[string]any{
					"id": c.id, "body": c.body, "user": map[string]string{"login": c.login},
					"issue_url": fmt.Sprintf("%s/studio/game/issues/%d", forgeURL, c.issue),
				})
			}
			json.NewEncoder(w).Encode(out)
		default:
			num, sub, _ := strings.Cut(strings.TrimPrefix(rest, "/"), "/")
			n, _ := strconv.Atoi(num)
			i := issue(n)
			switch {
			case i == nil:
				notFound()
			case sub == "" && r.Method == http.MethodGet:
				json.NewEncoder(w).Encode(i)
			case sub == "" && r.Method == http.MethodPatch:
				for k, v := range body {
					if k == "assignees" {
						// sent as logins, read back as users
						users := []map[string]string{}
						for _, l := range v.([]any) {
							users = append(users, map[string]string{"login": l.(string)})
						}
						v = users
					}
					i[k] = v
				}
				json.NewEncoder(w).Encode(i)
			case sub == "comments" && r.Method == http.MethodPost:
				comments = append(comments, comment{id: len(comments) + 1, issue: n, login: "sam", body: body["body"].(string)})
				w.WriteHeader(http.StatusCreated)
				w.Write([]byte(`{}`))
			default:
				notFound()
			}
		}
	}))
	t.Cleanup(srv.Close)
	forgeURL = srv.URL
	return forgeURL
}

// boardGame makes a game folder whose origin is studio/game on forgeURL,
// and a config that has it open, so the task board is fakeBoard's.
func boardGame(t *testing.T, forgeURL string) (dir string) {
	t.Helper()
	dir = t.TempDir()
	t.Setenv("COLLAB_CONFIG_DIR", t.TempDir())
	gitIn(t, dir, "init", "-q")
	gitIn(t, dir, "remote", "add", "origin", forgeURL+"/studio/game.git")
	cfg := &config.Config{Name: "Sam", ForgeUser: "sam", GameDir: dir, Harness: "opencode", ForgeURL: forgeURL, Token: "tok", Org: "studio"}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestStatusAndTasks(t *testing.T) {
	dir := boardGame(t, fakeBoard(t))
	os.WriteFile(filepath.Join(dir, "project.godot"), []byte("[application]\nconfig/name=\"Our Game\"\n"), 0o644)

	app := &App{}
	if err := app.AddTask("feature", "make the jump snappier", "Shorter wind-up before the jump."); err != nil {
		t.Fatal(err)
	}
	st := app.Status()
	if st.Game != "Our Game" || st.Dir != dir || st.Me != "Sam" || st.BoardMe != "sam" {
		t.Fatalf("status = %+v", st)
	}

	list := app.Tasks()
	if len(list) != 1 || list[0].Title != "Feature: make the jump snappier" || !strings.HasPrefix(list[0].Notes, "Shorter wind-up before the jump.") {
		t.Fatalf("tasks = %+v", list)
	}
	if err := app.Comment(list[0].ID, "maybe gate it behind a perk"); err != nil {
		t.Fatal(err)
	}
	got := app.Tasks()[0].Comments
	if len(got) != 1 || got[0].Text != "maybe gate it behind a perk" || got[0].By != "sam" {
		t.Fatalf("comments = %+v", got)
	}
}

// The window calls several methods at once; run with -race to check the
// shared config.
func TestConcurrentCalls(t *testing.T) {
	boardGame(t, fakeBoard(t))
	app := &App{}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(4)
		go func() { defer wg.Done(); app.Status() }()
		go func() { defer wg.Done(); app.Tasks() }()
		go func() { defer wg.Done(); app.SubmitState() }()
		go func() { defer wg.Done(); app.SetName("Sam") }()
	}
	wg.Wait()
}

func TestUpdateWithoutRepo(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COLLAB_CONFIG_DIR", dir)

	cfg := &config.Config{GameDir: dir}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}

	app := &App{}
	if _, err := app.Update(); err == nil {
		t.Fatal("expected an error for a folder that is not a repo")
	}
}

func TestProjectsAndComments(t *testing.T) {
	cfgDir := t.TempDir()
	dev := t.TempDir()
	t.Setenv("COLLAB_CONFIG_DIR", cfgDir)

	app := &App{}
	if s := app.GetSetup(); s.Joined || s.Configured {
		t.Fatalf("a fresh app should ask for an invite first: %+v", s)
	}

	// joined: the studio server is unreachable here, which Projects reports
	const forge = "http://127.0.0.1:1"
	if err := (&config.Config{Name: "Sam", ForgeURL: forge, Token: "tok", Org: "studio", ForgeUser: "sam"}).Save(); err != nil {
		t.Fatal(err)
	}
	app = &App{}
	if err := app.SaveSetup("claude", dev, " wt.exe "); err != nil {
		t.Fatal(err)
	}
	if s := app.GetSetup(); !s.Joined || !s.Configured || s.Harness != "claude" || s.Terminal != "wt.exe" || s.Name != "Sam" {
		t.Fatalf("setup = %+v", s)
	}
	if err := app.SaveSetup("custom", dev, ""); err == nil {
		t.Fatal("custom is no longer an assistant")
	}

	// a downloaded studio game, a repo from somewhere else, and a plain folder
	godot := filepath.Join(dev, "our_game")
	os.MkdirAll(godot, 0o755)
	os.WriteFile(filepath.Join(godot, "project.godot"), []byte("[application]\nconfig/name=\"Our Game\"\n"), 0o644)
	game.GitRun(godot, "init", "-q")
	game.GitRun(godot, "remote", "add", "origin", forge+"/studio/our_game.git")
	other := filepath.Join(dev, "pong-2")
	os.MkdirAll(other, 0o755)
	game.GitRun(other, "init", "-q")
	game.GitRun(other, "remote", "add", "origin", "https://elsewhere.test/me/pong.git")
	os.MkdirAll(filepath.Join(dev, "notes"), 0o755)

	lib, err := app.Projects()
	if err != nil {
		t.Fatal(err)
	}
	// only the studio game, and a note that the server could not be reached
	if list := lib.Games; len(list) != 1 || list[0].Name != "Our Game" || lib.Problem == "" {
		t.Fatalf("projects = %+v", lib)
	}

	if err := app.OpenProject(godot); err != nil {
		t.Fatal(err)
	}
	if st := app.Status(); st.Game != "Our Game" {
		t.Fatalf("status = %+v", st)
	}

	// tasks live on the server: a folder that isn't there has no board
	offline := filepath.Join(dev, "offline")
	os.MkdirAll(offline, 0o755)
	os.WriteFile(filepath.Join(offline, "project.godot"), []byte("[application]\n"), 0o644)
	if err := app.OpenProject(offline); err != nil {
		t.Fatal(err)
	}
	if list := app.Tasks(); len(list) != 0 {
		t.Fatalf("tasks = %+v", list)
	}
	if err := app.AddTask("bug", "double jump", "Pressing jump twice jumps twice."); err == nil || !strings.Contains(err.Error(), "not on the studio server") {
		t.Fatalf("AddTask off the server: %v", err)
	}
}

// An invite code survives closing the app before setup redeems it.
func TestInviteRemembered(t *testing.T) {
	t.Setenv("COLLAB_CONFIG_DIR", t.TempDir())

	if err := (&App{}).SaveInvite("  abc123 "); err != nil {
		t.Fatal(err)
	}
	// a new App is a new run: it reads the config from disk
	if s := (&App{}).GetSetup(); s.Invite != "abc123" || s.Joined {
		t.Fatalf("setup after restart = %+v", s)
	}
	if err := (&App{}).SaveInvite(""); err != nil {
		t.Fatal(err)
	}
	if s := (&App{}).GetSetup(); s.Invite != "" {
		t.Fatalf("invite not forgotten: %q", s.Invite)
	}
}

func TestExistingDir(t *testing.T) {
	dir := t.TempDir()
	if got := existingDir(filepath.Join(dir, "game_dev", "deeper")); got != dir {
		t.Fatalf("existingDir = %q, want %q", got, dir)
	}
	if got := existingDir(""); got != "" {
		t.Fatalf("existingDir(\"\") = %q", got)
	}
}

func TestAddTaskNeedsKindTitleAndDetails(t *testing.T) {
	boardGame(t, fakeBoard(t))
	app := &App{}
	for _, c := range [][3]string{
		{"", "double jump", "jumps twice"},      // no kind
		{"chore", "double jump", "jumps twice"}, // not bug or feature
		{"bug", "  ", "jumps twice"},            // no title
		{"bug", "double jump", " \n "},          // no description
	} {
		if err := app.AddTask(c[0], c[1], c[2]); err == nil {
			t.Errorf("AddTask%q should fail", c)
		}
	}
	if list := app.Tasks(); len(list) != 0 {
		t.Fatalf("nothing should be added: %+v", list)
	}
}

// BUILD brings the game's house rules and the collab skill up to this
// collab before the assistant starts, whichever assistant it is.
func TestBuildRefreshesRulesAndSkill(t *testing.T) {
	gameDir := t.TempDir()
	t.Setenv("COLLAB_CONFIG_DIR", t.TempDir())
	if err := (&config.Config{Name: "Sam", Harness: "gpt", GameDir: gameDir, Terminal: "wt.exe"}).Save(); err != nil {
		t.Fatal(err)
	}
	orig := startTerminal
	var gotTerminal string
	startTerminal = func(dir, line string, env []string, terminal string) error {
		gotTerminal = terminal
		return nil
	}
	t.Cleanup(func() { startTerminal = orig })

	// a game from an older collab: its own rules, an old skill file
	old := filepath.Join(gameDir, ".claude", "skills", "collab", "commands.md")
	if err := os.MkdirAll(filepath.Dir(old), 0o755); err != nil {
		t.Fatal(err)
	}
	for path, s := range map[string]string{"AGENTS.md": "old rules", ".claude/skills/collab/commands.md": "old"} {
		if err := os.WriteFile(filepath.Join(gameDir, path), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := (&App{}).Build(""); err != nil {
		t.Fatal(err)
	}
	if gotTerminal != "wt.exe" {
		t.Errorf("BUILD opened in %q, want the setup's terminal", gotTerminal)
	}
	for _, name := range templates.Rules {
		want, _ := templates.Read(name)
		if b, err := os.ReadFile(filepath.Join(gameDir, filepath.FromSlash(name))); err != nil || string(b) != string(want) {
			t.Errorf("after BUILD %s is not this collab's (%v)", name, err)
		}
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("a skill file this collab no longer has is still there")
	}
}
