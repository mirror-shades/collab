// Package templates holds the files copied into a new game folder.
package templates

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
)

// Game is the templates/game folder: the assistant rules (AGENTS.md, with
// CLAUDE.md pointing at it), the design doc, and git settings.
//
//go:embed all:game
var Game embed.FS

// Files are the templates, by name.
var Files = []string{"AGENTS.md", "CLAUDE.md", "GAME.md", ".gitignore", ".gitattributes"}

// Copy writes each template into dir unless a file of that name is already
// there. It reports which ones it wrote.
func Copy(dir string) (wrote []string, err error) {
	for _, name := range Files {
		dest := filepath.Join(dir, name)
		if _, err := os.Stat(dest); err == nil {
			continue
		}
		b, err := Game.ReadFile("game/" + name)
		if err != nil {
			return wrote, fmt.Errorf("missing template %s: %v", name, err)
		}
		if err := os.WriteFile(dest, b, 0o644); err != nil {
			return wrote, fmt.Errorf("could not write %s: %v", name, err)
		}
		wrote = append(wrote, name)
	}
	return wrote, nil
}
