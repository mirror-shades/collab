// Package templates holds the files copied into a new game folder.
package templates

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Game is the templates/game folder: the assistant rules (AGENTS.md, with
// CLAUDE.md pointing at it), the collab skill, the design doc, and git
// settings.
//
//go:embed all:game
var Game embed.FS

// Instructions are the rules files an assistant reads as it starts: the
// house rules, in AGENTS.md (Codex, OpenCode), and CLAUDE.md pointing at it
// (Claude Code).
var Instructions = []string{"AGENTS.md", "CLAUDE.md"}

// SkillDirs are where the collab skill goes in a game, the reference for
// the launcher's commands that AGENTS.md points at: .agents/skills for
// Codex and OpenCode, .claude/skills for Claude Code. The template keeps
// one copy, in the first.
var SkillDirs = []string{".agents/skills/collab", ".claude/skills/collab"}

// skillFiles are the collab skill's files, in each of SkillDirs, by their
// path in it: whatever the template's skill folder holds, so a file added
// there reaches every game without another list to keep in step.
var skillFiles = func() []string {
	root := "game/" + SkillDirs[0]
	var files []string
	err := fs.WalkDir(Game, root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, strings.TrimPrefix(p, root+"/"))
		}
		return err
	})
	if err != nil || !slices.Contains(files, "SKILL.md") {
		panic(fmt.Sprintf("templates: the collab skill is missing from %s: %v", root, err))
	}
	return files
}()

// Rules are the templates that belong to collab rather than to the game:
// the house rules and the collab skill, by their path in a game folder
// (with / separators). Refresh keeps them current.
var Rules = rules()

// Files are the templates, by their path in a game folder.
var Files = append(rules(), "GAME.md", ".gitignore", ".gitattributes")

func rules() []string {
	r := slices.Clone(Instructions)
	for _, dir := range SkillDirs {
		for _, f := range skillFiles {
			r = append(r, dir+"/"+f)
		}
	}
	return r
}

// Read returns the template for name, its path in a game folder. Every
// skill folder gets the one copy of the skill.
func Read(name string) ([]byte, error) {
	for _, dir := range SkillDirs[1:] {
		if rest, ok := strings.CutPrefix(name, dir+"/"); ok {
			name = SkillDirs[0] + "/" + rest
		}
	}
	return Game.ReadFile("game/" + name)
}

// write puts b at name in dir, making its folders.
func write(dir, name string, b []byte) error {
	dest := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dest, b, 0o644)
}

// Refresh brings the rules files in dir, the house rules and the collab
// skill, up to this version of collab: it rewrites any that differ (line
// endings aside: git may have checked them out with CRLF) or are missing,
// and takes out files an older collab put in the skill's folders that this
// one no longer has. It reports which ones it wrote or took out. One file
// it can't write doesn't stop the rest. The game's own files (GAME.md, the
// git settings, its other skills) are never touched.
func Refresh(dir string) (changed []string, err error) {
	var errs []error
	for _, name := range Rules {
		want, err := Read(name)
		if err != nil {
			errs = append(errs, fmt.Errorf("missing template %s: %v", name, err))
			continue
		}
		dest := filepath.Join(dir, filepath.FromSlash(name))
		if have, err := os.ReadFile(dest); err == nil &&
			bytes.Equal(bytes.ReplaceAll(have, []byte("\r\n"), []byte("\n")), want) {
			continue
		}
		if err := write(dir, name, want); err != nil {
			errs = append(errs, fmt.Errorf("could not write %s: %v", name, err))
			continue
		}
		changed = append(changed, name)
	}
	for _, skill := range SkillDirs {
		root := filepath.Join(dir, filepath.FromSlash(skill))
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil // a missing folder has nothing stale in it
			}
			rel, _ := filepath.Rel(root, p)
			if slices.Contains(skillFiles, filepath.ToSlash(rel)) {
				return nil
			}
			if err := os.Remove(p); err != nil {
				errs = append(errs, fmt.Errorf("could not remove %s: %v", p, err))
				return nil
			}
			changed = append(changed, skill+"/"+filepath.ToSlash(rel))
			return nil
		})
	}
	return changed, errors.Join(errs...)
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
		dest := filepath.Join(dir, filepath.FromSlash(name))
		b, err := Read(name)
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
		if err := write(dir, name, b); err != nil {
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
