package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"collab/internal/config"
	"collab/internal/game"
	"collab/templates"
)

// writeFiles makes the files (relative path -> content) under dir.
func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// oldGame is a Godot game made before joining the studio, with its own
// ignore rules, a design doc, its own assistant notes, a big ignored folder
// and Godot's cache.
func oldGame(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"project.godot": "config_version=5\n\n[application]\n\nconfig/name=\"Orb Walk\"\n" +
			"config/description=\"Lanes, spawners and champions.\"\nrun/main_scene=\"res://scenes/menu.tscn\"\n" +
			"config/features=PackedStringArray(\"4.7\", \"Forward Plus\")\n",
		".gitignore":        "# Godot 4+ specific ignores\n.godot/\nmatch_logs/\n",
		"scripts/player.gd": "extends Node\n",
		"scenes/menu.tscn":  "[gd_scene format=3]\n",
		"design.md":         "# Orb Walk design\n",
		"AGENTS.md":         "# House rules\n\nRun tools/check.gd before committing.\n",
		"CLAUDE.md":         "@AGENTS.md\n",
		"match_logs/1.json": strings.Repeat("x", 2<<20), // ignored, and over a megabyte
		".godot/cache.bin":  "cache",
		"export/game.apk":   "an export",                // the studio's rules leave exports out
		"preview_out/a.png": strings.Repeat("p", 2<<20), // the game doesn't ignore it, but it's only screenshots
	})
	return dir
}

// joinedApp is an App that has joined a fake studio, with a dev folder.
func joinedApp(t *testing.T) (app *App, dev, bareDir string) {
	t.Helper()
	forgeURL, bareDir := fakeStudio(t)
	dev = t.TempDir()
	t.Setenv("COLLAB_CONFIG_DIR", t.TempDir())
	cfg := &config.Config{Name: "Sam", ForgeUser: "sam", DevDir: dev, ForgeURL: forgeURL, Token: "tok", Org: "studio"}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	return &App{}, dev, bareDir
}

func needsLFS(t *testing.T) {
	t.Helper()
	if !game.LFSReady() {
		t.Skip("Git LFS is not installed")
	}
}

func TestLookAtGame(t *testing.T) {
	src := oldGame(t)
	app, _, _ := joinedApp(t)
	g, err := app.LookAtGame(src)
	if err != nil {
		t.Fatal(err)
	}
	if g.Name != "Orb Walk" || g.Description != "Lanes, spawners and champions." {
		t.Errorf("name %q, description %q", g.Name, g.Description)
	}
	// project.godot, .gitignore, player.gd, menu.tscn, design.md, AGENTS.md, CLAUDE.md, a.png
	if g.Files != 8 {
		t.Errorf("files = %d, want 8", g.Files)
	}
	if len(g.Folders) != 1 || g.Folders[0].Path != "preview_out" {
		t.Errorf("biggest folders %+v, want preview_out only", g.Folders)
	}
	if len(g.Left) != 1 || g.Left[0].Path != "match_logs" {
		t.Errorf("left out %+v, want match_logs only", g.Left)
	}

	if _, err := app.LookAtGame(t.TempDir()); err == nil || !strings.Contains(err.Error(), "project.godot") {
		t.Errorf("a folder without project.godot: %v", err)
	}
}

func TestAddGame(t *testing.T) {
	needsLFS(t)
	src := oldGame(t)
	app, dev, bareDir := joinedApp(t)

	p, err := app.AddGame(src, "Orb Walk", "A lane game.", []string{"preview_out"})
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dev, "orb_walk")
	if p.Dir != dest {
		t.Fatalf("project = %+v", p)
	}

	for _, f := range []string{"scripts/player.gd", "scenes/menu.tscn", "design.md", "GAME.md"} {
		if _, err := os.Stat(filepath.Join(dest, f)); err != nil {
			t.Errorf("missing %s", f)
		}
	}
	for _, f := range []string{"match_logs", ".godot", "export", "preview_out"} {
		if _, err := os.Stat(filepath.Join(dest, f)); err == nil {
			t.Errorf("%s should have stayed behind", f)
		}
	}

	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(dest, name))
		return string(b)
	}
	rules, _ := templates.Game.ReadFile("game/AGENTS.md")
	if read("AGENTS.md") != string(rules) {
		t.Error("AGENTS.md should be collab's rules")
	}
	for _, dir := range templates.SkillDirs {
		if read(dir+"/SKILL.md") == "" {
			t.Errorf("the game has no collab skill in %s", dir)
		}
	}
	doc := read("GAME.md")
	for _, want := range []string{"# Orb Walk", "A lane game.", "design.md", "res://scenes/menu.tscn",
		notesHeading, "Run tools/check.gd before committing.", "### House rules"} {
		if !strings.Contains(doc, want) {
			t.Errorf("GAME.md lacks %q:\n%s", want, doc)
		}
	}
	if strings.Contains(doc, "@AGENTS.md") {
		t.Error("a CLAUDE.md that only points at AGENTS.md has nothing to keep")
	}
	if ignore := read(".gitignore"); !strings.Contains(ignore, "match_logs/") || !strings.Contains(ignore, "/.collab/") ||
		!strings.Contains(ignore, "/preview_out/") {
		t.Errorf("the .gitignore should be the game's plus the studio's:\n%s", ignore)
	}
	if attrs := read(".gitattributes"); !strings.Contains(attrs, "filter=lfs") {
		t.Error("the game should get the studio's LFS rules")
	}

	// it all reached the server
	out, err := game.GitOut(filepath.Join(bareDir, "orb_walk.git"), "ls-tree", "-r", "--name-only", "main")
	if err != nil || !strings.Contains(out, "scripts/player.gd") || strings.Contains(out, "match_logs") {
		t.Fatalf("on the server: %q %v", out, err)
	}

	// the original is untouched
	if b, _ := os.ReadFile(filepath.Join(src, "AGENTS.md")); !strings.Contains(string(b), "House rules") {
		t.Error("the original folder changed")
	}
	if game.IsRepo(src) {
		t.Error("the original became a repository")
	}

	// adding it again is refused: the name is taken
	if _, err := app.AddGame(src, "Orb Walk", "", nil); err == nil || !strings.Contains(err.Error(), "already") {
		t.Errorf("adding twice: %v", err)
	}
	// and it is the open game
	if dir := app.snapshot().GameDir; dir != dest {
		t.Errorf("open game = %q, want %q", dir, dest)
	}

	// an upload that stopped partway: the files are saved, not sent. Adding
	// again sends them.
	writeFiles(t, dest, map[string]string{"scripts/late.gd": "extends Node\n"})
	gitIn(t, dest, "add", "-A")
	gitIn(t, dest, "commit", "-q", "-m", "Bring Orb Walk into the studio")
	if _, err := app.AddGame(src, "Orb Walk", "", nil); err != nil {
		t.Fatalf("carrying on: %v", err)
	}
	out, err = game.GitOut(filepath.Join(bareDir, "orb_walk.git"), "ls-tree", "-r", "--name-only", "main")
	if err != nil || !strings.Contains(out, "scripts/late.gd") {
		t.Errorf("carrying on did not upload: %q %v", out, err)
	}
	if strings.Count(read("GAME.md"), notesHeading) != 1 {
		t.Error("carrying on added the old notes twice")
	}
}

// A game with its own git history comes in as it is now: what it tracks
// and what is new, not what was deleted, and its history stays behind.
func TestAddGameFromRepository(t *testing.T) {
	needsLFS(t)
	src := oldGame(t)
	gitIn(t, src, "init", "-q", "-b", "main")
	gitIn(t, src, "config", "user.name", "Sam")
	gitIn(t, src, "config", "user.email", "sam@example.com")
	writeFiles(t, src, map[string]string{"old.gd": "extends Node\n"})
	gitIn(t, src, "add", "-A")
	gitIn(t, src, "commit", "-q", "-m", "old work")
	if err := os.Remove(filepath.Join(src, "old.gd")); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, src, map[string]string{"scripts/new.gd": "extends Node\n"}) // not committed yet

	app, dev, _ := joinedApp(t)
	p, err := app.AddGame(src, "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Dir != filepath.Join(dev, "orb_walk") { // named from project.godot
		t.Fatalf("project = %+v", p)
	}
	if _, err := os.Stat(filepath.Join(p.Dir, "scripts", "new.gd")); err != nil {
		t.Error("uncommitted work should come along")
	}
	if _, err := os.Stat(filepath.Join(p.Dir, "old.gd")); err == nil {
		t.Error("a deleted file came back")
	}
	if out, _ := game.GitOut(p.Dir, "log", "--format=%s"); strings.Contains(out, "old work") {
		t.Errorf("the old history came along: %q", out)
	}
	if out, _ := game.GitOut(src, "log", "--format=%s"); out != "old work" {
		t.Errorf("the original's history changed: %q", out)
	}
}

func TestAddGameRefuses(t *testing.T) {
	app, dev, _ := joinedApp(t)

	// a game already in the dev folder under the same name
	src := filepath.Join(dev, "orb_walk")
	if err := os.CopyFS(src, os.DirFS(oldGame(t))); err != nil {
		t.Fatal(err)
	}
	if _, err := app.AddGame(src, "Orb Walk", "", nil); err == nil || !strings.Contains(err.Error(), "another name") {
		t.Errorf("same folder: %v", err)
	}

	// a folder that is in the way
	writeFiles(t, dev, map[string]string{"taken/notes.txt": "mine"})
	if _, err := app.AddGame(oldGame(t), "Taken", "", nil); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("folder in the way: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dev, "taken", "notes.txt")); string(b) != "mine" {
		t.Error("the folder in the way was touched")
	}
}

func TestDemoteHeadings(t *testing.T) {
	in := "# Rules\n\n```sh\n# a comment\n```\n## More"
	want := "### Rules\n\n```sh\n# a comment\n```\n#### More"
	if got := demoteHeadings(in); got != want {
		t.Errorf("demoteHeadings = %q, want %q", got, want)
	}
}
