package templates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCopyWritesEveryTemplateOnce(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "GAME.md"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	wrote, err := Copy(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(wrote) != len(Files)-1 {
		t.Errorf("wrote %v, want every template but GAME.md", wrote)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "GAME.md")); string(b) != "mine" {
		t.Errorf("existing GAME.md was overwritten")
	}
}

func TestRefreshUpdatesOnlyTheRules(t *testing.T) {
	dir := t.TempDir()
	write := func(name, s string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(dir, name))
		return string(b)
	}
	write("AGENTS.md", "old rules")
	write("GAME.md", "our game")

	wrote, err := Refresh(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(wrote) != 2 { // AGENTS.md was old, CLAUDE.md missing
		t.Fatalf("wrote %v", wrote)
	}
	want, _ := Game.ReadFile("game/AGENTS.md")
	if read("AGENTS.md") != string(want) {
		t.Error("AGENTS.md was not updated")
	}
	if read("GAME.md") != "our game" {
		t.Error("GAME.md belongs to the game and must not change")
	}

	// current already, even with the CRLF endings a Windows checkout has
	write("AGENTS.md", strings.ReplaceAll(string(want), "\n", "\r\n"))
	if wrote, err := Refresh(dir); err != nil || len(wrote) != 0 {
		t.Fatalf("second refresh wrote %v, %v", wrote, err)
	}
}

// A game with its own git settings keeps them and gains the studio's
// missing lines, so its art still goes through LFS.
func TestCopyMergesGitSettings(t *testing.T) {
	dir := t.TempDir()
	own := "# Godot 4+ specific ignores\r\n.godot/\r\nmatch_logs/\r\n"
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(own), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".gitattributes"), []byte("* text=auto   eol=lf\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wrote, err := Copy(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(wrote) != len(Files) {
		t.Errorf("wrote %v, want every file", wrote)
	}

	ignore, _ := os.ReadFile(filepath.Join(dir, ".gitignore"))
	s := string(ignore)
	if !strings.HasPrefix(s, own) {
		t.Errorf("the game's own lines changed:\n%s", s)
	}
	if strings.Count(s, ".godot/") != 1 {
		t.Errorf(".godot/ is there twice:\n%s", s)
	}
	for _, want := range []string{mergeHeader, "/.collab/", "*.apk", "# launcher scratch"} {
		if !strings.Contains(s, want) {
			t.Errorf(".gitignore lacks %q:\n%s", want, s)
		}
	}

	attrs, _ := os.ReadFile(filepath.Join(dir, ".gitattributes"))
	a := string(attrs)
	if strings.Count(a, "text=auto") != 1 {
		t.Errorf("the line ending rule is there twice (spacing should not matter):\n%s", a)
	}
	if !strings.Contains(a, "*.[pP][nN][gG]") || !strings.Contains(a, "filter=lfs") {
		t.Errorf(".gitattributes lacks the LFS rules:\n%s", a)
	}

	// a second copy adds nothing
	if wrote, err := Copy(dir); err != nil || len(wrote) != 0 {
		t.Errorf("second copy wrote %v, %v", wrote, err)
	}
}

// The LFS rules match an extension in any case: on Linux *.png alone would
// leave a .PNG out of LFS.
func TestAttributesMatchAnyCase(t *testing.T) {
	b, err := Game.ReadFile("game/.gitattributes")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 || !strings.Contains(line, "filter=lfs") {
			continue
		}
		ext := strings.TrimPrefix(f[0], "*.")
		for _, r := range strings.NewReplacer("[", "", "]", "").Replace(ext) {
			if r >= 'a' && r <= 'z' && !strings.Contains(ext, "["+string(r)+string(r-32)+"]") {
				t.Errorf("%s does not match upper case", f[0])
				break
			}
		}
	}
}
