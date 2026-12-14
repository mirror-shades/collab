//go:build e2e

// End-to-end tests against a real Forgejo. They start the join server in
// this process, then drive the app the way two members would: join, make a
// game, use the task board, BUILD, SUBMIT (push, pull request, merge) and
// get each other's changes.
//
// They need a throwaway Forgejo and a site admin token for it:
//
//	eval "$(bash e2e/forgejo.sh)"
//	go test -tags e2e -run E2E -count=1 -v ./internal/app
//
// Without COLLAB_E2E_FORGE_URL and COLLAB_E2E_ADMIN_TOKEN they skip. Every
// run makes its own organization, so a forge can be reused between runs.
package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"collab/internal/forge"
	"collab/internal/game"
	"collab/internal/join"
	"collab/internal/server"
	"collab/internal/tasks"
)

// member is one person with their own computer: app data, git settings
// (with their own credential store) and dev folder.
type member struct {
	name      string
	cfgDir    string
	gitGlobal string
	dev       string
	app       *App
}

func newMember(t *testing.T, name string) *member {
	t.Helper()
	root := t.TempDir()
	m := &member{
		name:      name,
		cfgDir:    filepath.Join(root, "config"),
		gitGlobal: filepath.Join(root, "gitconfig"),
		dev:       filepath.Join(root, "dev"),
		app:       &App{},
	}
	creds := filepath.ToSlash(filepath.Join(root, "creds"))
	if err := os.WriteFile(m.gitGlobal, []byte("[credential]\n\thelper = store --file="+creds+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return m
}

// use switches this process to m's computer. The test registers the
// variables with t.Setenv first, so they are restored at the end.
func (m *member) use(t *testing.T) *App {
	t.Helper()
	os.Setenv("COLLAB_CONFIG_DIR", m.cfgDir)
	os.Setenv("GIT_CONFIG_GLOBAL", m.gitGlobal)
	return m.app
}

// login is the forge login saved on m's own computer. It reads the file
// rather than the app: member.use switches the process-wide COLLAB_CONFIG_DIR,
// so an app's cached config follows whoever used it last, not its own member.
func (m *member) login() string {
	b, err := os.ReadFile(filepath.Join(m.cfgDir, "config.json"))
	if err != nil {
		return ""
	}
	var cfg struct {
		ForgeUser string `json:"forge_user"`
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return ""
	}
	return cfg.ForgeUser
}

func randHex(t *testing.T, n int) string {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

func logins(t *tasks.Task) []string {
	out := []string{}
	for _, p := range t.Assigned {
		out = append(out, p.Login)
	}
	return out
}

func findTask(list []tasks.Task, title string) *tasks.Task {
	for i := range list {
		if list[i].Title == title {
			return &list[i]
		}
	}
	return nil
}

func TestE2E(t *testing.T) {
	forgeURL := strings.TrimRight(os.Getenv("COLLAB_E2E_FORGE_URL"), "/")
	adminToken := os.Getenv("COLLAB_E2E_ADMIN_TOKEN")
	if forgeURL == "" || adminToken == "" {
		t.Skip("set COLLAB_E2E_FORGE_URL and COLLAB_E2E_ADMIN_TOKEN (see e2e/forgejo.sh)")
	}
	t.Setenv("COLLAB_CONFIG_DIR", "")
	t.Setenv("GIT_CONFIG_GLOBAL", "")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1") // no system-wide credential helper
	t.Setenv("COLLAB_TASK", "")
	t.Setenv("GIT_TERMINAL_PROMPT", "0") // fail rather than ask for a password

	// BUILD would open a terminal window: record what it would run instead
	type launched struct {
		dir, line string
		env       []string
	}
	var builds []launched
	orig := startTerminal
	startTerminal = func(dir, line string, env []string, terminal string) error {
		builds = append(builds, launched{dir, line, env})
		return nil
	}
	t.Cleanup(func() { startTerminal = orig })

	// the join server, in this process, against the real forge
	org := "e2e-" + randHex(t, 4)
	invites, err := server.OpenInvites(filepath.Join(t.TempDir(), "invites.json"))
	if err != nil {
		t.Fatal(err)
	}
	fg := server.NewForgejo(forgeURL, adminToken, org)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := fg.EnsureOrg(ctx); err != nil {
		t.Fatalf("EnsureOrg: %v", err)
	}
	joinSrv := httptest.NewServer(server.New(invites, fg, server.Config{ForgeURL: forgeURL, Org: org}, nil).Handler())
	defer joinSrv.Close()
	newInvite := func(t *testing.T) string {
		t.Helper()
		inv, err := invites.Create(time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return joinSrv.URL + "/join/" + inv.Code
	}

	ada, bob := newMember(t, "Ada"), newMember(t, "Bob")
	gameTitle := "E2E Game " + randHex(t, 2)
	taskTitle := "Bug: the ball sticks to the paddle"
	var gameURL, taskID string

	step := func(name string, fn func(t *testing.T)) {
		if !t.Run(name, fn) {
			t.FailNow() // later steps build on this one
		}
	}

	step("invite check", func(t *testing.T) {
		app := ada.use(t)
		link := newInvite(t)
		if err := app.CheckInvite(link); err != nil {
			t.Fatalf("a fresh invite: %v", err)
		}
		if err := app.CheckInvite(joinSrv.URL + "/join/000000000000"); err == nil || !strings.Contains(err.Error(), "isn't valid") {
			t.Fatalf("an unknown invite: %v", err)
		}
		// checking does not use it up
		if err := app.CheckInvite(link); err != nil {
			t.Fatalf("checked twice: %v", err)
		}
	})

	step("join", func(t *testing.T) {
		app := ada.use(t)
		link := newInvite(t)
		if err := app.JoinServer(link, ada.name); err != nil {
			t.Fatalf("JoinServer: %v", err)
		}
		if err := app.SaveSetup("claude", ada.dev, ""); err != nil {
			t.Fatal(err)
		}
		s := app.GetSetup()
		if !s.Joined || !s.Configured || ada.login() == "" {
			t.Fatalf("setup after joining = %+v, login %q", s, ada.login())
		}
		u, err := forge.New(forgeURL, app.snapshot().Token).CurrentUser()
		if err != nil {
			t.Fatalf("the new token does not work: %v", err)
		}
		if u.Login != ada.login() || u.FullName != ada.name {
			t.Errorf("forge user = %+v, want login %q named %q", u, ada.login(), ada.name)
		}

		// an invite is single use
		bob.use(t)
		if err := bob.app.JoinServer(link, bob.name); err == nil {
			t.Fatal("joined twice with one invite")
		}
	})

	step("new game", func(t *testing.T) {
		app := ada.use(t)
		p, err := app.NewGame(gameTitle, "A game the end-to-end tests made.", "2d")
		if err != nil {
			t.Fatalf("NewGame: %v", err)
		}
		gameURL = p.CloneURL
		for _, f := range []string{"project.godot", "GAME.md", "AGENTS.md", ".agents/skills/collab/SKILL.md", ".claude/skills/collab/SKILL.md"} {
			if _, err := os.Stat(filepath.Join(p.Dir, f)); err != nil {
				t.Errorf("%s: %v", f, err)
			}
		}
		lib, err := app.Projects()
		if err != nil || lib.Problem != "" {
			t.Fatalf("Projects: %v %q", err, lib.Problem)
		}
		if len(lib.Games) != 1 || lib.Games[0].Dir != p.Dir || lib.Games[0].Name != gameTitle {
			t.Fatalf("games = %+v, want just %q in %s", lib.Games, gameTitle, p.Dir)
		}
		if st := app.SubmitState(); st.Can {
			t.Errorf("something to submit on a new game: %+v", st)
		}
		if s := app.CheckSync(); s.State != "current" || s.Dirty {
			t.Errorf("sync = %+v, want current and clean", s)
		}
		// the first change reached the server
		h := app.History()
		if len(h) == 0 || h[0].Subject != "Start "+gameTitle || h[0].Author != ada.name {
			t.Errorf("history = %+v", h)
		}
	})

	step("task board", func(t *testing.T) {
		app := ada.use(t)
		if err := app.AddTask("bug", strings.TrimPrefix(taskTitle, "Bug: "), "It stays stuck until the next serve."); err != nil {
			t.Fatalf("AddTask: %v", err)
		}
		task := findTask(app.Tasks(), taskTitle)
		if task == nil {
			t.Fatalf("%q is not on the board: %+v", taskTitle, app.Tasks())
		}
		taskID = task.ID
		if tasks.Done(*task) || len(task.Assigned) != 0 {
			t.Errorf("new task = %+v, want open and unassigned", task)
		}
		if err := app.Comment(taskID, "It happens on the second serve."); err != nil {
			t.Fatalf("Comment: %v", err)
		}
		task = findTask(app.Tasks(), taskTitle)
		if len(task.Comments) != 1 || task.Comments[0].By != ada.login() || task.Comments[0].Name != ada.name {
			t.Errorf("comments = %+v", task.Comments)
		}
		if st := app.Status(); st.BoardMe != ada.login() || st.Game != gameTitle {
			t.Errorf("status = %+v", st)
		}
	})

	step("build", func(t *testing.T) {
		app := ada.use(t)
		builds = nil
		if _, err := app.Build(taskID); err != nil {
			t.Fatalf("Build: %v", err)
		}
		if len(builds) != 1 {
			t.Fatalf("Build opened %d terminals", len(builds))
		}
		dir := app.snapshot().GameDir
		if builds[0].dir != dir || !strings.Contains(builds[0].line, "claude") {
			t.Errorf("terminal = %+v", builds[0])
		}
		env := strings.Join(builds[0].env, "\n")
		if !strings.Contains(env, "COLLAB_TASK="+taskID+"\n") {
			t.Errorf("the assistant was not told its task #%s", taskID)
		}
		brief, err := os.ReadFile(filepath.Join(dir, ".collab", "task.md"))
		if err != nil || !strings.Contains(string(brief), taskTitle) || !strings.Contains(string(brief), "second serve") {
			t.Errorf("brief = %q, %v", brief, err)
		}
		// BUILD leaves the board alone; people assign themselves
		task, err := tasks.Get(app.snapshot(), taskID)
		if err != nil || len(task.Assigned) != 0 {
			t.Fatalf("after BUILD the task is %+v, %v; want it unassigned", task, err)
		}
		if err := app.Assign(taskID, true); err != nil {
			t.Fatalf("Assign: %v", err)
		}
		task, err = tasks.Get(app.snapshot(), taskID)
		if err != nil || strings.Join(logins(task), ",") != ada.login() {
			t.Fatalf("after assigning the task is %+v, %v; want Ada on it", task, err)
		}
	})

	step("assistant commands", func(t *testing.T) {
		ada.use(t)
		os.Setenv("COLLAB_TASK", taskID)
		defer os.Setenv("COLLAB_TASK", "")
		run := func(stdin string, args ...string) string {
			t.Helper()
			var out, errOut bytes.Buffer
			if code := RunTaskCommand(args, strings.NewReader(stdin), &out, &errOut); code != 0 {
				t.Fatalf("collab task %v: exit %d: %s", args, code, errOut.String())
			}
			return out.String()
		}
		run("", "comment", "Found it: the paddle's collision box is too tall.")
		run("Seen while fixing the paddle.", "add", "Feature: a second ball", "-")
		show := run("", "show")
		if !strings.Contains(show, taskTitle) || !strings.Contains(show, "collision box") {
			t.Errorf("show = %q", show)
		}
		task := findTask(ada.app.Tasks(), "Feature: a second ball")
		if task == nil || len(task.Comments) != 1 || !strings.Contains(task.Comments[0].Text, "#"+taskID) {
			t.Errorf("the follow-up task = %+v", task)
		}
	})

	step("second member", func(t *testing.T) {
		app := bob.use(t)
		if err := app.JoinServer(newInvite(t), bob.name); err != nil {
			t.Fatalf("JoinServer: %v", err)
		}
		if err := app.SaveSetup("opencode", bob.dev, ""); err != nil {
			t.Fatal(err)
		}
		if bob.login() == ada.login() {
			t.Fatalf("two members share the login %q", bob.login())
		}
		lib, err := app.Projects()
		if err != nil || len(lib.Games) != 1 || lib.Games[0].Dir != "" || lib.Games[0].CloneURL != gameURL {
			t.Fatalf("Bob's games = %+v, %v; want %s, not downloaded", lib.Games, err, gameURL)
		}
		if _, err := app.Download(gameURL); err != nil {
			t.Fatalf("Download: %v", err)
		}
		if st := app.Status(); st.Game != gameTitle || st.BoardMe != bob.login() {
			t.Errorf("status = %+v", st)
		}
		// Bob joins Ada on her task, then leaves it to her
		if err := app.Assign(taskID, true); err != nil {
			t.Fatalf("Bob Assign: %v", err)
		}
		task, err := tasks.Get(app.snapshot(), taskID)
		if err != nil || strings.Join(logins(task), ",") != ada.login()+","+bob.login() {
			t.Errorf("with Bob on it the task is %+v, %v; want Ada and Bob", task, err)
		}
		if err := app.Assign(taskID, false); err != nil {
			t.Fatalf("Bob unassign: %v", err)
		}
		task, err = tasks.Get(app.snapshot(), taskID)
		if err != nil || strings.Join(logins(task), ",") != ada.login() {
			t.Errorf("after Bob left the task is %+v, %v; want only Ada", task, err)
		}
	})

	step("submit", func(t *testing.T) {
		app := ada.use(t)
		dir := app.snapshot().GameDir
		// what the assistant would do: a branch, a change, a commit
		gitIn(t, dir, "checkout", "-q", "-b", "fix-paddle")
		if err := os.WriteFile(filepath.Join(dir, "paddle.gd"), []byte("extends Node2D\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitIn(t, dir, "add", "paddle.gd")
		gitIn(t, dir, "commit", "-q", "-m", "Shorten the paddle's collision box")

		st := app.SubmitState()
		// described by its one commit, not by a task
		if !st.Can || st.Branch != "fix-paddle" || st.Title != "Shorten the paddle's collision box" || st.Body != "" {
			t.Fatalf("SubmitState = %+v", st)
		}
		msg, err := app.Submit(st.Title, "The ball no longer sticks.")
		if err != nil {
			t.Fatalf("Submit: %v", err)
		}
		if !strings.Contains(msg, "Sent and merged") || strings.Contains(msg, "Task") {
			t.Fatalf("Submit said %q", msg)
		}
		if b := game.Branch(dir); b != "main" {
			t.Errorf("on %q after submitting, want main", b)
		}
		if _, err := os.Stat(filepath.Join(dir, "paddle.gd")); err != nil {
			t.Errorf("main does not have the change: %v", err)
		}
		// SUBMIT leaves the board alone: the assistant closes the task
		task, err := tasks.GetWithComments(app.snapshot(), taskID)
		if err != nil || tasks.Done(*task) {
			t.Fatalf("after SUBMIT the task is %+v, %v; want it still open", task, err)
		}
		comments := len(task.Comments)

		os.Setenv("COLLAB_TASK", taskID)
		defer os.Setenv("COLLAB_TASK", "")
		var out, errOut bytes.Buffer
		if code := RunTaskCommand([]string{"done"}, strings.NewReader(""), &out, &errOut); code != 0 {
			t.Fatalf("collab task done: exit %d: %s", code, errOut.String())
		}
		task, err = tasks.GetWithComments(app.snapshot(), taskID)
		if err != nil || !tasks.Done(*task) {
			t.Errorf("after task done the task is %+v, %v; want it done", task, err)
		}
		if task != nil && len(task.Comments) != comments {
			t.Errorf("closing posted a comment: %+v", task.Comments)
		}
	})

	step("updates", func(t *testing.T) {
		app := bob.use(t)
		s := app.CheckSync()
		if s.State != "behind" || s.Behind < 1 {
			t.Fatalf("Bob's sync = %+v, want behind", s)
		}
		msg, err := app.Update()
		if err != nil || !strings.HasPrefix(msg, "Got ") {
			t.Fatalf("Update = %q, %v", msg, err)
		}
		if s := app.CheckSync(); s.State != "current" {
			t.Errorf("after updating, sync = %+v", s)
		}
		found := false
		for _, c := range app.History() {
			found = found || c.Subject == "Shorten the paddle's collision box"
		}
		if !found {
			t.Errorf("Bob's history lacks Ada's change: %+v", app.History())
		}
	})

	step("a big board", func(t *testing.T) {
		// past one page of issues (50) and one page of comments (50), so
		// the app's paging runs against the real forge
		app := ada.use(t)
		cfg := app.snapshot()
		owner, repo, err := forge.SplitRepoURL(cfg.RepoURL)
		if err != nil {
			t.Fatal(err)
		}
		c := forge.New(cfg.ForgeURL, cfg.Token)
		for i := 1; i <= 55; i++ {
			if _, err := c.CreateIssue(owner, repo, fmt.Sprintf("Idea %d", i), ""); err != nil {
				t.Fatal(err)
			}
		}
		last := ""
		for i := 1; i <= 60; i++ {
			last = fmt.Sprintf("Note %d", i)
			if err := app.Comment(taskID, last); err != nil {
				t.Fatal(err)
			}
		}
		list := app.Tasks()
		if len(list) < 57 || findTask(list, "Idea 1") == nil || findTask(list, "Idea 55") == nil {
			t.Fatalf("the board has %d tasks, want every one of the 57", len(list))
		}
		newest, err := c.ListRepoComments(owner, repo, 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(newest) != 50 || newest[len(newest)-1].Body != last {
			t.Errorf("one page of comments: %d, ending %q; want the newest 50, ending %q", len(newest), newest[len(newest)-1].Body, last)
		}
		task, err := tasks.GetWithComments(cfg, taskID)
		if err != nil || len(task.Comments) == 0 || task.Comments[len(task.Comments)-1].Text != last {
			t.Errorf("the task's discussion does not end with %q: %v", last, err)
		}
	})

	step("token refresh", func(t *testing.T) {
		app := ada.use(t)
		cfg := app.snapshot()
		resp, err := join.Refresh(joinSrv.URL, cfg.ForgeUser, cfg.Token)
		if err != nil {
			t.Fatalf("Refresh: %v", err)
		}
		if resp.Token == "" || resp.Token == cfg.Token || resp.User != cfg.ForgeUser {
			t.Fatalf("refresh gave %+v", resp)
		}
		if _, err := forge.New(forgeURL, resp.Token).CurrentUser(); err != nil {
			t.Errorf("the new token does not work: %v", err)
		}
		if _, err := forge.New(forgeURL, cfg.Token).CurrentUser(); err == nil {
			t.Error("the old token still works")
		}
		// someone else's token can't be swapped for Ada's
		if _, err := join.Refresh(joinSrv.URL, cfg.ForgeUser, bob.app.snapshot().Token); err == nil {
			t.Error("Bob's token was refreshed as Ada")
		}
	})
}
