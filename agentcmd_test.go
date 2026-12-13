package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"collab/internal/config"
	"collab/internal/tasks"
	"collab/templates"
)

// runAgent runs `collab <args...>` as the assistant would.
func runAgent(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	var code int
	switch args[0] {
	case "task":
		code = runTaskCommand(args[1:], strings.NewReader(stdin), &out, &errOut)
	case "asset":
		code = runAssetCommand(args[1:], &out, &errOut)
	default:
		code = runAgentCommand(args[0], args[1:], strings.NewReader(stdin), &out, &errOut)
	}
	return code, out.String(), errOut.String()
}

// The assistant can do on the board whatever the person can in the
// window: read it, comment on, assign and finish any task, and add ideas.
func TestTaskCommandsOnAnyTask(t *testing.T) {
	boardGame(t, fakeBoard(t))
	app := &App{}
	for _, title := range []string{"make the jump snappier", "add a pause menu"} {
		if err := app.AddTask("feature", title, "Details."); err != nil {
			t.Fatal(err)
		}
	}
	list := app.Tasks()
	mine, other := list[0].ID, list[1].ID
	t.Setenv("COLLAB_TASK", mine)

	code, out, e := runAgent(t, "", "task", "list")
	if code != 0 || !strings.Contains(out, "#"+mine+" ") || !strings.Contains(out, "your task") || !strings.Contains(out, "add a pause menu") {
		t.Fatalf("list: %d %q %q", code, out, e)
	}
	if code, out, e := runAgent(t, "", "task", "show", "#"+other); code != 0 || !strings.Contains(out, "add a pause menu") {
		t.Fatalf("show another task: %d %q %q", code, out, e)
	}
	if code, _, e := runAgent(t, "", "task", "comment", other, "Sam says the menu should pause music too."); code != 0 {
		t.Fatalf("comment on another task: %s", e)
	}
	got, _ := tasks.GetWithComments(app.snapshot(), other)
	if len(got.Comments) != 1 || got.Comments[0].Text != commentPrefix+"Sam says the menu should pause music too." {
		t.Fatalf("comments = %+v", got.Comments)
	}

	if code, _, e := runAgent(t, "", "task", "assign", other); code != 0 {
		t.Fatalf("assign: %s", e)
	}
	if got, _ := tasks.Get(app.snapshot(), other); len(got.Assigned) != 1 || got.Assigned[0].Login != "sam" {
		t.Fatalf("after assign: %+v", got.Assigned)
	}
	if code, _, e := runAgent(t, "", "task", "unassign", other); code != 0 {
		t.Fatalf("unassign: %s", e)
	}
	if got, _ := tasks.Get(app.snapshot(), other); len(got.Assigned) != 0 {
		t.Fatalf("after unassign: %+v", got.Assigned)
	}

	// + New, for the person: prefixed, details as the notes
	if code, out, e := runAgent(t, "Pressing jump in the air jumps again, once.", "task", "add", "Double jump", "-", "--feature"); code != 0 || !strings.Contains(out, "Feature: Double jump") {
		t.Fatalf("add --feature: %d %q %q", code, out, e)
	}
	list = app.Tasks()
	if added := list[len(list)-1]; added.Title != "Feature: Double jump" || !strings.HasPrefix(added.Notes, "Pressing jump") {
		t.Fatalf("added = %+v", added)
	}
	if code, _, _ := runAgent(t, "", "task", "add", "No details", "--bug"); code == 0 {
		t.Fatal("a bug without details was added")
	}

	if code, _, e := runAgent(t, "", "task", "done", other); code != 0 {
		t.Fatalf("done: %s", e)
	}
	if _, out, _ := runAgent(t, "", "task", "list"); strings.Contains(out, "add a pause menu") {
		t.Errorf("a done task is listed:\n%s", out)
	}
	code, out, _ = runAgent(t, "", "task", "list", "--all", "--json")
	var all []tasks.Task
	if code != 0 || json.Unmarshal([]byte(out), &all) != nil || len(all) != 3 {
		t.Fatalf("list --all --json: %d %q", code, out)
	}

	// without a task, the ones that need one say how to name one
	t.Setenv("COLLAB_TASK", "")
	if code, _, e := runAgent(t, "", "task", "done"); code == 0 || !strings.Contains(e, "task list") {
		t.Fatalf("done without a task: %d %q", code, e)
	}
}

func TestGameCommands(t *testing.T) {
	s := newSettingsStudio(t)
	_, dir := settingsApp(t, s)
	s.add("tetris", "Blocks.")

	code, out, e := runAgent(t, "", "game", "show")
	if code != 0 || !strings.Contains(out, "Name: Pong") || !strings.Contains(out, "Bats and a ball.") {
		t.Fatalf("game show: %d %q %q", code, out, e)
	}
	if code, _, e := runAgent(t, "Two bats.", "game", "describe", "-"); code != 0 {
		t.Fatalf("describe: %s", e)
	}
	if len(s.commits) != 1 || s.commits[0]["message"] != "Describe the game" || !strings.Contains(s.files["project.godot"], `config/description="Two bats."`) {
		t.Fatalf("commits = %v\n%s", s.commits, s.files["project.godot"])
	}

	code, out, e = runAgent(t, "", "games", "list", "--json")
	var lib Library
	if code != 0 || json.Unmarshal([]byte(out), &lib) != nil || len(lib.Games) != 2 || lib.Games[0].Dir != dir || lib.Games[1].Name != "Tetris" {
		t.Fatalf("games list: %d %q %q", code, out, e)
	}
	if code, _, e := runAgent(t, "", "game", "archive"); code != 0 {
		t.Fatalf("archive: %s", e)
	}
	if code, _, _ := runAgent(t, "", "games", "restore", "tetris"); code == 0 {
		t.Fatal("restored a game that isn't archived")
	}
	if code, out, e := runAgent(t, "", "games", "restore", "pong"); code != 0 || !strings.Contains(out, "back on") {
		t.Fatalf("restore: %d %q %q", code, out, e)
	}
	if s.repos["pong"]["archived"] != false {
		t.Errorf("pong = %v", s.repos["pong"])
	}

	// SUBMIT refuses with nothing to send, saying why
	if code, _, e := runAgent(t, "", "submit"); code != 1 || !strings.Contains(e, "Nothing") {
		t.Fatalf("submit on main: %d %q", code, e)
	}
	if code, out, _ := runAgent(t, "", "status", "--json"); code != 0 || !strings.Contains(out, `"canSubmit": false`) {
		t.Fatalf("status: %d %q", code, out)
	}
}

// A command works on the game it runs in, and the window keeps its own
// open game while seeing what the command changed.
func TestCommandKeepsWindowGame(t *testing.T) {
	s := newSettingsStudio(t)
	window, dir := settingsApp(t, s)
	if window.Status().Me != "Sam" {
		t.Fatal("setup")
	}

	other := filepath.Join(filepath.Dir(dir), "tetris")
	gitIn(t, filepath.Dir(dir), "init", "-q", "-b", "main", other)
	gitIn(t, other, "remote", "add", "origin", s.url+"/studio/tetris.git")
	os.WriteFile(filepath.Join(other, "project.godot"), []byte("[application]\nconfig/name=\"Tetris\"\n"), 0o644)
	os.MkdirAll(filepath.Join(other, "scenes"), 0o755)
	t.Chdir(filepath.Join(other, "scenes"))

	code, out, e := runAgent(t, "", "status", "--json")
	var st AgentStatus
	if code != 0 || json.Unmarshal([]byte(out), &st) != nil || st.Game != "Tetris" || !samePath(st.Folder, other) {
		t.Fatalf("status from the other game: %d %q %q", code, out, e)
	}
	if code, _, e := runAgent(t, "", "setup", "name", "Alex"); code != 0 {
		t.Fatalf("setup name: %s", e)
	}
	if code, _, e := runAgent(t, "", "setup", "terminal", "wt.exe"); code != 0 {
		t.Fatalf("setup terminal: %s", e)
	}
	if me := window.Status().Me; me != "Alex" {
		t.Errorf("the window still says %q", me)
	}
	if g := window.snapshot().GameDir; g != dir {
		t.Errorf("the window's open game moved to %q", g)
	}
	if cfg, _ := config.Load(); cfg.GameDir != dir || cfg.Name != "Alex" || cfg.Terminal != "wt.exe" {
		t.Errorf("saved config = %+v", cfg)
	}
}

func TestAssetDraftCommands(t *testing.T) {
	a, g := artApp(t, &fakeArtServer{})
	t.Setenv("COLLAB_CONFIG_DIR", t.TempDir())
	if err := (&config.Config{GameDir: g, Name: "Sam"}).Save(); err != nil {
		t.Fatal(err)
	}
	item, err := a.ArtGenerate(ArtRequest{Kind: "image", Name: "knight", Description: "a small knight", Width: 32})
	if err != nil {
		t.Fatal(err)
	}
	waitArt(t, a, item.ID)

	code, out, e := runAgent(t, "", "asset", "drafts")
	if code != 0 || !strings.Contains(out, item.ID) || !strings.Contains(out, "ready") {
		t.Fatalf("drafts: %d %q %q", code, out, e)
	}
	if code, _, _ := runAgent(t, "", "asset", "stop", item.ID); code == 0 {
		t.Error("stopped a draft that is finished")
	}
	if code, out, e := runAgent(t, "", "asset", "add", item.ID, "assets/art"); code != 0 || !strings.Contains(out, "assets/art/knight.png") {
		t.Fatalf("add: %d %q %q", code, out, e)
	}
	if _, err := os.Stat(filepath.Join(g, "assets", "art", "knight.png")); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := runAgent(t, "", "asset", "add", item.ID, "assets/art"); code == 0 {
		t.Error("added over an existing file without --replace")
	}
	if code, _, e := runAgent(t, "", "asset", "add", item.ID, "assets/art", "--replace"); code != 0 {
		t.Errorf("--replace: %s", e)
	}
	if code, _, e := runAgent(t, "", "asset", "discard", item.ID); code != 0 {
		t.Fatalf("discard: %s", e)
	}
	if _, err := os.Stat(filepath.Join(artStaging(g), item.ID)); err == nil {
		t.Error("the draft is still there")
	}
	if _, err := os.Stat(filepath.Join(g, "assets", "art", "knight.png")); err != nil {
		t.Error("discarding took the copy out of the game")
	}
}

func TestAgentHelpAndUsage(t *testing.T) {
	t.Setenv("COLLAB_CONFIG_DIR", t.TempDir())
	if code, out, _ := runAgent(t, "", "help"); code != 0 || !strings.Contains(out, "games add") {
		t.Fatalf("help: %d %q", code, out)
	}
	for _, args := range [][]string{{"game"}, {"games", "fly"}, {"setup", "reset"}, {"history", "x"}, {"app", "go"}} {
		if code, _, e := runAgent(t, "", args...); code != 1 || !strings.Contains(e, "collab") {
			t.Errorf("%v: %d %q", args, code, e)
		}
	}
	// everything main routes to runAgentCommand is handled there
	for name := range agentCommands {
		if name == "help" {
			continue
		}
		_, _, e := runAgent(t, "", name, "--no-such-flag", "x", "y", "z")
		if strings.Contains(e, "unknown command") {
			t.Errorf("%s is routed but not handled", name)
		}
	}
}

// The collab skill is the assistant's only reference for these commands,
// so each one main routes here has a row in it.
func TestSkillListsEveryCommand(t *testing.T) {
	b, err := templates.Read(templates.SkillDirs[0] + "/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	skill := string(b)
	for name := range agentCommands {
		if name != "help" && !strings.Contains(skill, "`"+name) {
			t.Errorf("the collab skill does not show `%s`", name)
		}
	}
	for _, name := range []string{"task list", "task show", "task add", "task comment", "task assign", "task done", "asset ..."} {
		if !strings.Contains(skill, name) {
			t.Errorf("the collab skill does not show %s", name)
		}
	}
}
