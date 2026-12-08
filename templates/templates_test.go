package templates

import (
	"os"
	"path/filepath"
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
