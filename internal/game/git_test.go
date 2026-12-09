package game

import (
	"collab/internal/config"

	"os/exec"
	"testing"
)

func TestHistory(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("init", "-q")
	run("-c", "user.name=Sam", "-c", "user.email=s@x", "commit", "-q", "--allow-empty",
		"-m", "Feature: wasd movement", "-m", "- can be set in game menu\n- uses same system as arrow keys",
		"-m", "Co-Authored-By: Bot <b@x>")

	list, err := History(dir, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("history = %+v", list)
	}
	c := list[0]
	if c.Subject != "Feature: wasd movement" || c.Author != "Sam" {
		t.Fatalf("change = %+v", c)
	}
	if c.Body != "- can be set in game menu\n- uses same system as arrow keys" {
		t.Fatalf("body = %q", c.Body)
	}
}

func TestSyncRepoMigratesOldJoin(t *testing.T) {
	cfg := &config.Config{ForgeURL: "https://git.example.com", Token: "t", RepoURL: "https://git.example.com/studio/game.git"}
	SyncRepo(cfg)
	if cfg.Org != "studio" {
		t.Fatalf("org = %q", cfg.Org)
	}
	if cfg.RepoURL != "" {
		t.Fatalf("no game open, but repo = %q", cfg.RepoURL)
	}
}

// The refusal comes before git runs, so this never touches a credential
// store.
func TestConfigureCredentialsRejectsLineBreaks(t *testing.T) {
	cases := [][2]string{
		{"sam", "tok\nhost=evil.example.com"},
		{"sam", "tok\r"},
		{"sam\npassword=x", "tok"},
		{"sam\r\n", "tok"},
	}
	for _, c := range cases {
		if err := ConfigureCredentials("https://git.example.com", c[0], c[1]); err == nil {
			t.Errorf("user %q, token %q accepted", c[0], c[1])
		}
	}
}
