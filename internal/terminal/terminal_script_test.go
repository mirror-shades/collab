//go:build !windows

package terminal

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTerminalScript(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	env := append(os.Environ(), "COLLAB_TEST=it's \"quoted\" $HOME", "COLLAB_TEST=last wins")
	script, err := terminalScript(dir, `printf '%s|%s' "$COLLAB_TEST" "$(pwd)" > out && exit 0`, env, ".sh")
	if err != nil {
		t.Fatal(err)
	}
	if b, err := exec.Command("sh", script).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	wd, _ := filepath.EvalSymlinks(dir)
	if want := "last wins|"; !strings.HasPrefix(string(got), want) {
		t.Errorf("got %q, want prefix %q", got, want)
	}
	if !strings.HasSuffix(string(got), "|"+wd) && !strings.HasSuffix(string(got), "|"+dir) {
		t.Errorf("ran in %q, want %q", got, dir)
	}
	if _, err := os.Stat(script); !os.IsNotExist(err) {
		t.Errorf("script was not removed")
	}
}
