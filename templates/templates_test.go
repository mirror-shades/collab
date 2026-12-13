package templates

import (
	"os"
	"path/filepath"
	"slices"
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
	if len(wrote) != len(Rules) { // AGENTS.md was old, the rest missing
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

// Every assistant finds the collab skill: Codex and OpenCode in
// .agents/skills, Claude Code in .claude/skills, the same files in both.
func TestRefreshWritesTheSkillForEveryAssistant(t *testing.T) {
	dir := t.TempDir()
	if _, err := Refresh(dir); err != nil {
		t.Fatal(err)
	}
	for _, f := range skillFiles {
		want, err := Game.ReadFile("game/.agents/skills/collab/" + f)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range SkillDirs {
			b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(d), f))
			if err != nil || string(b) != string(want) {
				t.Errorf("%s/%s is not the skill's (%v)", d, f, err)
			}
		}
	}
}

// Codex reads at most 32 KiB of AGENTS.md and drops the rest without a
// word, so the house rules must stay well under it: the launcher's
// reference belongs in the collab skill.
func TestRulesFitCodex(t *testing.T) {
	const limit = 32 << 10
	b, err := Game.ReadFile("game/AGENTS.md")
	if err != nil {
		t.Fatal(err)
	}
	if len(b) > limit*3/4 {
		t.Errorf("AGENTS.md is %d bytes; keep it under %d (Codex stops reading at %d). Move reference material into the collab skill.", len(b), limit*3/4, limit)
	}
}

// The skill's front matter is what an assistant sees before loading it:
// a name matching its folder and a description, as plain YAML.
func TestSkillFrontMatter(t *testing.T) {
	b, err := Read(SkillDirs[0] + "/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	head, _, ok := strings.Cut(strings.TrimPrefix(string(b), "---\n"), "\n---\n")
	if !ok || !strings.HasPrefix(string(b), "---\n") {
		t.Fatal("SKILL.md has no front matter")
	}
	fields := map[string]string{}
	for _, line := range strings.Split(head, "\n") {
		k, v, ok := strings.Cut(line, ": ")
		if !ok {
			t.Fatalf("front matter line %q is not key: value", line)
		}
		if strings.Contains(v, ": ") {
			t.Errorf("%s has \": \" in it, which YAML reads as a mapping", k)
		}
		fields[k] = v
	}
	if fields["name"] != "collab" {
		t.Errorf("name is %q, want collab (its folder)", fields["name"])
	}
	if d := fields["description"]; d == "" || len(d) > 1024 {
		t.Errorf("description is %d characters; it must be 1 to 1024", len(d))
	}
}

// The skill's folders belong to collab: what it no longer ships goes, and
// the game's own skills stay.
func TestRefreshTakesOutStaleSkillFiles(t *testing.T) {
	dir := t.TempDir()
	put := func(name string) string {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	stale := put(SkillDirs[0] + "/old-commands.md")
	nested := put(SkillDirs[1] + "/refs/gone.md")
	own := put(".claude/skills/level-design/SKILL.md")

	changed, err := Refresh(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{stale, nested} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s is still there", p)
		}
	}
	if _, err := os.Stat(own); err != nil {
		t.Error("the game's own skill was taken out")
	}
	if !slices.Contains(changed, SkillDirs[0]+"/old-commands.md") {
		t.Errorf("changed = %v, want the stale file reported", changed)
	}
}

// One file that can't be written doesn't keep the others old.
func TestRefreshCarriesOnPastAFailure(t *testing.T) {
	dir := t.TempDir()
	// a folder where AGENTS.md should be: it can't be written
	if err := os.Mkdir(filepath.Join(dir, "AGENTS.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	changed, err := Refresh(dir)
	if err == nil || !strings.Contains(err.Error(), "AGENTS.md") {
		t.Errorf("err = %v, want AGENTS.md named", err)
	}
	for _, d := range SkillDirs {
		if !slices.Contains(changed, d+"/SKILL.md") {
			t.Errorf("%s/SKILL.md was not written: %v", d, changed)
		}
	}
}
