package main

import (
	"os/exec"
	"path/filepath"
	"testing"

	"collab/internal/config"
	"collab/internal/game"
)

// syncPair makes a server repository with one change on main and two
// copies of it: ada's, who sends changes, and bob's, whose copy is opened in
// the app.
func syncPair(t *testing.T) (app *App, ada, bob string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	bare := filepath.Join(root, "game.git")
	ada, bob = filepath.Join(root, "ada"), filepath.Join(root, "bob")
	gitIn(t, "", "init", "-q", "--bare", "-b", "main", bare)
	gitIn(t, "", "clone", "-q", bare, ada)
	commitIn(t, ada, "Start")
	gitIn(t, ada, "push", "-q", "origin", "main")
	gitIn(t, "", "clone", "-q", bare, bob)
	gitIn(t, bob, "config", "user.name", "Bob")
	gitIn(t, bob, "config", "user.email", "bob@collab.local")

	t.Setenv("COLLAB_CONFIG_DIR", t.TempDir())
	if err := (&config.Config{Name: "Bob", GameDir: bob}).Save(); err != nil {
		t.Fatal(err)
	}
	return &App{}, ada, bob
}

// commitIn makes an empty commit as Ada.
func commitIn(t *testing.T, dir, subject string) {
	t.Helper()
	gitIn(t, dir, "-c", "user.name=Ada", "-c", "user.email=ada@collab.local",
		"commit", "-q", "--allow-empty", "-m", subject)
}

// adaSends puts a change on main on the server.
func adaSends(t *testing.T, ada, subject string) {
	t.Helper()
	commitIn(t, ada, subject)
	gitIn(t, ada, "push", "-q", "origin", "main")
}

// Downloading a game already downloaded used to open the old copy as it
// was. On main with nothing unsaved it now catches up first.
func TestCatchUpOnMain(t *testing.T) {
	app, ada, bob := syncPair(t)
	adaSends(t, ada, "Faster paddle")
	if s := app.CheckSync(); s.State != "behind" || s.Behind != 1 || s.MainBehind != 0 {
		t.Fatalf("before catching up, sync = %+v", s)
	}
	catchUp(bob)
	if game.Head(bob) != game.Head(ada) {
		t.Fatalf("bob is at %s, ada at %s", game.Head(bob), game.Head(ada))
	}
	if s := app.CheckSync(); s.State != "current" {
		t.Fatalf("after catching up, sync = %+v", s)
	}
}

// A task branch stays as it is: merging main into it is the assistant's job.
func TestCatchUpLeavesBranchAlone(t *testing.T) {
	_, ada, bob := syncPair(t)
	gitIn(t, bob, "switch", "-q", "-c", "work/jump")
	before := game.Head(bob)
	adaSends(t, ada, "Faster paddle")
	catchUp(bob)
	if game.Head(bob) != before || game.Branch(bob) != "work/jump" {
		t.Fatalf("catchUp moved the branch: %s on %s", game.Head(bob), game.Branch(bob))
	}
}

// A task branch that tracks its own copy on the server (as after a
// SUBMIT that could not merge) looked up to date while main moved on.
func TestSyncCountsMainOnTrackedBranch(t *testing.T) {
	app, ada, bob := syncPair(t)
	gitIn(t, bob, "switch", "-q", "-c", "work/jump")
	commitIn(t, bob, "Higher jump")
	gitIn(t, bob, "push", "-q", "-u", "origin", "work/jump")
	adaSends(t, ada, "Faster paddle")
	adaSends(t, ada, "Bigger ball")

	s := app.CheckSync()
	if s.State != "current" || s.Behind != 0 || s.MainBehind != 2 || s.Branch != "work/jump" {
		t.Fatalf("sync = %+v, want current on its branch, 2 behind main", s)
	}
	if !projectHasUpdate(bob) {
		t.Error("the game list shows no update for a branch behind main")
	}
}

// A branch not on the server yet only has main to compare with; Update
// can't pull into it, so it must not be offered.
func TestSyncCountsMainOnLocalBranch(t *testing.T) {
	app, ada, bob := syncPair(t)
	gitIn(t, bob, "switch", "-q", "-c", "work/jump")
	adaSends(t, ada, "Faster paddle")

	if s := app.CheckSync(); s.State != "current" || s.Behind != 0 || s.MainBehind != 1 {
		t.Fatalf("sync = %+v, want no Update offered, 1 behind main", s)
	}
	if _, err := app.Update(); err == nil {
		t.Error("Update on a branch not on the server should say why it can't")
	}
}
