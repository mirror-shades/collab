// Package templates holds the files copied into a new game folder.
package templates

import (
	"bytes"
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

// Rules are the templates that belong to collab rather than to the game:
// the house rules every game's assistant follows. Refresh keeps them current.
var Rules = []string{"AGENTS.md", "CLAUDE.md"}

// Refresh brings the rules files in dir up to this version of collab,
// rewriting any that differ (line endings aside: git may have checked them
// out with CRLF) or are missing. It reports which ones it wrote. The game's
// own files (GAME.md and the git settings) are never touched.
func Refresh(dir string) (wrote []string, err error) {
	for _, name := range Rules {
		want, err := Game.ReadFile("game/" + name)
		if err != nil {
			return wrote, fmt.Errorf("missing template %s: %v", name, err)
		}
		dest := filepath.Join(dir, name)
		if have, err := os.ReadFile(dest); err == nil &&
			bytes.Equal(bytes.ReplaceAll(have, []byte("\r\n"), []byte("\n")), want) {
			continue
		}
		if err := os.WriteFile(dest, want, 0o644); err != nil {
			return wrote, fmt.Errorf("could not write %s: %v", name, err)
		}
		wrote = append(wrote, name)
	}
	return wrote, nil
}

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
