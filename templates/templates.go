// Package templates holds the files copied into a new game folder.
package templates

import (
	"bytes"
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

// Merged are the git settings. A game that already has its own keeps them,
// and gets the template's lines it lacks added at the end: without them its
// art would skip LFS, or its editor caches would be uploaded.
var Merged = []string{".gitignore", ".gitattributes"}

// Copy writes each template into dir unless a file of that name is already
// there; the git settings (Merged) that are already there get the
// template's missing lines instead. It reports which files it wrote or
// changed.
func Copy(dir string) (wrote []string, err error) {
	for _, name := range Files {
		dest := filepath.Join(dir, name)
		b, err := Game.ReadFile("game/" + name)
		if err != nil {
			return wrote, fmt.Errorf("missing template %s: %v", name, err)
		}
		if have, err := os.ReadFile(dest); err == nil {
			if !slices.Contains(Merged, name) {
				continue
			}
			merged, changed := merge(have, b)
			if !changed {
				continue
			}
			b = merged
		}
		if err := os.WriteFile(dest, b, 0o644); err != nil {
			return wrote, fmt.Errorf("could not write %s: %v", name, err)
		}
		wrote = append(wrote, name)
	}
	return wrote, nil
}

// mergeHeader starts the lines merge adds.
const mergeHeader = "# Added by collab: the studio's settings this game did not have yet"

// merge adds to have the rule lines of want that have lacks (spacing aside),
// each group under its comment from want, after a header. Comments and blank
// lines alone never count as missing. It reports whether anything was added.
func merge(have, want []byte) ([]byte, bool) {
	key := func(line string) string { return strings.Join(strings.Fields(line), " ") }
	rule := func(k string) bool { return k != "" && !strings.HasPrefix(k, "#") }

	present := map[string]bool{}
	for _, line := range strings.Split(string(have), "\n") {
		if k := key(line); rule(k) {
			present[k] = true
		}
	}

	var added []string
	var comments []string // the comment over the rules being read
	for _, line := range strings.Split(string(want), "\n") {
		k := key(line)
		switch {
		case k == "":
			comments = nil
		case !rule(k):
			comments = append(comments, line)
		case !present[k]:
			if comments != nil {
				added = append(added, "")
				added = append(added, comments...)
				comments = nil
			}
			added = append(added, line)
			present[k] = true
		}
	}
	if len(added) == 0 {
		return have, false
	}

	out := string(have) // kept byte for byte
	if strings.TrimSpace(out) != "" {
		if !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		out += "\n"
	}
	out += mergeHeader + "\n" + strings.TrimLeft(strings.Join(added, "\n"), "\n") + "\n"
	return []byte(out), true
}
