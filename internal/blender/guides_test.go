package blender

import (
	"io/fs"
	"strings"
	"testing"
)

// Changes to the embedded instructions should be an explicit review decision.
func TestReviewedSnapshot(t *testing.T) {
	skills, err := Skills("")
	if err != nil || len(skills) != 94 {
		t.Fatalf("skills: %d, %v", len(skills), err)
	}
	for _, skill := range skills {
		body, err := Guide(skill.Name)
		if err != nil || skill.Description == "" || !strings.HasPrefix(body, "# ") {
			t.Errorf("missing or malformed skill %q: %v", skill.Name, err)
		}
	}
	refs := 0
	err = fs.WalkDir(guides, "guides", func(p string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		name := strings.TrimPrefix(p, "guides/")
		switch {
		case name == "LICENSE", entry.Name() == "SKILL.md":
		case strings.Contains(p, "/references/") && strings.HasSuffix(p, ".md"):
			refs++
		default:
			t.Errorf("unexpected file in Blender references: %s", p)
		}
		body, err := Guide(name)
		if err != nil || body == "" || strings.Contains(strings.ToLower(body), "meshy") {
			t.Errorf("missing or excluded content in %s: %v", name, err)
		}
		return nil
	})
	if err != nil || refs != 175 {
		t.Fatalf("references: %d, %v", refs, err)
	}
	for _, bad := range []string{"meshy-3d", "meshy-3d/SKILL.md", "../README.md", "/LICENSE", "references/../LICENSE", "C:\\file.md"} {
		if _, err := Guide(bad); err == nil {
			t.Errorf("unexpected access to %s", bad)
		}
	}
}
