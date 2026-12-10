package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"collab/internal/forge"
	"collab/internal/game"
	"collab/templates"
)

// ---- adding a game that already exists on this computer ----
//
// A Godot game someone made before joining the studio comes in as a copy:
// a new repository on the studio server, downloaded into the dev folder, the
// game's files copied in (what its own .gitignore and the studio's leave
// out stays behind), the templates added, and everything uploaded as the
// first change. The original folder is never touched, and its git history,
// if it has one, stays there.

// addProgress is the event the window listens to while a game is added:
// one line saying what is happening now.
const addProgress = "addgame:progress"

// GameFolder is what the add screen shows about a folder before adding it.
type GameFolder struct {
	Dir         string    `json:"dir"`
	Name        string    `json:"name"`        // from project.godot
	Description string    `json:"description"` // config/description, if it has one
	Files       int       `json:"files"`       // what will be copied and uploaded
	Bytes       int64     `json:"bytes"`
	Left        []LeftOut `json:"left"`    // the biggest things left behind
	Folders     []LeftOut `json:"folders"` // the biggest folders going up, which the person may leave out
}

// LeftOut is a file or folder, with its size: one the game ignores, or
// one of its biggest folders.
type LeftOut struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
	Files int    `json:"files"` // how many of the game's files it holds (biggest folders only)
}

// ChooseGameFolder opens the folder picker for a game to add.
func (a *App) ChooseGameFolder() (string, error) {
	if a.ctx == nil {
		return "", fmt.Errorf("no window")
	}
	home, _ := os.UserHomeDir()
	return wruntime.OpenDirectoryDialog(a.ctx, wruntime.OpenDialogOptions{
		Title:            "Choose the game's folder (the one with project.godot)",
		DefaultDirectory: home,
	})
}

// LookAtGame checks that dir is a Godot game that can be added, and says
// what adding it would upload and leave behind.
func (a *App) LookAtGame(dir string) (GameFolder, error) {
	cfg := a.snapshot()
	dir, err := gameSource(dir, cfg.ForgeURL)
	if err != nil {
		return GameFolder{}, err
	}
	files, err := gameFiles(dir)
	if err != nil {
		return GameFolder{}, err
	}
	g := GameFolder{
		Dir:         dir,
		Name:        projectName(dir),
		Description: godotSetting(dir, "config/description"),
		Files:       len(files),
		Left:        []LeftOut{},
	}
	folders := map[string]LeftOut{}
	for _, f := range files {
		if fi, err := os.Stat(filepath.Join(dir, f)); err == nil {
			g.Bytes += fi.Size()
			if top, _, nested := strings.Cut(f, "/"); nested {
				l := folders[top]
				l.Path, l.Bytes, l.Files = top, l.Bytes+fi.Size(), l.Files+1
				folders[top] = l
			}
		}
	}
	g.Folders = biggest(folders)
	if left, err := leftOut(dir); err == nil {
		g.Left = left
	}
	return g, nil
}

// AddGame brings the Godot game in dir into the studio as name, described
// by description, and opens it. The top-level folders in leave (from
// LookAtGame's Folders) stay behind, and are ignored from then on. If an
// earlier try stopped partway (the upload failed, say), it picks up where
// that one left off.
func (a *App) AddGame(dir, name, description string, leave []string) (Project, error) {
	cfg := a.snapshot()
	if !joined(cfg) {
		return Project{}, fmt.Errorf("join the studio server first")
	}
	if cfg.DevDir == "" {
		return Project{}, fmt.Errorf("finish setup first")
	}
	if err := needLFS(); err != nil {
		return Project{}, err
	}
	src, err := gameSource(dir, cfg.ForgeURL)
	if err != nil {
		return Project{}, err
	}
	title := strings.TrimSpace(name)
	if title == "" {
		title = projectName(src)
	}
	folder := folderName(title)
	if folder == "" {
		return Project{}, fmt.Errorf("give the game a name")
	}
	description = strings.TrimSpace(description)
	dest := filepath.Join(cfg.DevDir, folder)
	if samePath(dest, src) {
		return Project{}, fmt.Errorf("the game is already in your dev folder as %s. collab adds a copy and leaves the original alone, "+
			"so the copy needs a folder of its own: give it another name", src)
	}

	a.progress("Checking the studio server...")
	client := forge.New(cfg.ForgeURL, cfg.Token)
	repos, err := client.ListOrgRepos(cfg.Org)
	if err != nil {
		return Project{}, fmt.Errorf("could not reach the studio server: %v", err)
	}
	var cloneURL string
	for _, r := range repos {
		if strings.EqualFold(r.Name, folder) {
			cloneURL = r.CloneURL
		}
	}
	resume := cloneURL != "" && game.IsRepo(dest) && game.RemoteURL(dest) == cloneURL && unfinished(dest)
	switch {
	case resume:
		// an earlier try made the game and its folder: finish it
	case cloneURL != "":
		return Project{}, fmt.Errorf("there is already a game called %s in the studio: give this one another name", folder)
	default:
		if entries, err := os.ReadDir(dest); err == nil && len(entries) > 0 {
			return Project{}, fmt.Errorf("%s already exists: give the game another name", dest)
		}
	}

	files, err := gameFiles(src)
	if err != nil {
		return Project{}, err
	}
	files = slices.DeleteFunc(files, func(f string) bool {
		top, _, nested := strings.Cut(f, "/")
		return nested && slices.Contains(leave, top)
	})
	if len(files) == 0 {
		return Project{}, fmt.Errorf("found nothing to add in %s", src)
	}

	if !resume {
		a.progress("Making the game on the studio server...")
		summary := description
		if summary == "" {
			summary = title
		}
		repo, err := client.CreateOrgRepo(cfg.Org, folder, summary)
		if err != nil {
			return Project{}, fmt.Errorf("could not create the game on the server: %v", err)
		}
		cloneURL = repo.CloneURL
		if err := game.GitRun(cfg.DevDir, "clone", cloneURL, dest); err != nil {
			return Project{}, fmt.Errorf("made the game on the server, but could not download it: %v", err)
		}
	}
	if err := a.studioSettings(dest); err != nil {
		return Project{}, err
	}

	// an earlier try that got as far as saving the files only needs to upload
	last, _ := game.GitOut(dest, "log", "-1", "--format=%s")
	if !resume || !strings.HasPrefix(last, "Bring ") {
		if err := a.copyGame(src, dest, files); err != nil {
			return Project{}, err
		}
		if err := adoptGame(dest, title, description); err != nil {
			return Project{}, err
		}
		if err := ignoreFolders(dest, leave); err != nil {
			return Project{}, err
		}
	}

	a.progress("Getting the files ready to upload...")
	if err := game.GitRun(dest, "add", "-A"); err != nil {
		return Project{}, err
	}
	if _, err := game.GitOut(dest, "diff", "--cached", "--quiet"); err != nil { // something staged
		if err := game.GitRun(dest, "commit", "-q", "-m", "Bring "+title+" into the studio"); err != nil {
			return Project{}, fmt.Errorf("could not save the game's files: %v", err)
		}
	}
	a.progress("Uploading...")
	err = game.GitStream(dest, func(line string) {
		if strings.HasPrefix(line, "Uploading LFS objects") || strings.HasPrefix(line, "Writing objects") {
			a.progress("Uploading: " + strings.TrimPrefix(strings.TrimPrefix(line, "Uploading LFS objects:"), "Writing objects:"))
		}
	}, "push", "--progress", "origin", "HEAD")
	if err != nil {
		return Project{}, fmt.Errorf("the game is on the server but its files did not finish uploading (%v). "+
			"Press Add to the studio again to carry on where it stopped", err)
	}
	return a.opened(dest, cloneURL)
}

// unfinished reports whether dest, a game AddGame made, never finished
// uploading: it has not saved the files yet, or saved them and has not
// sent them.
func unfinished(dest string) bool {
	last, _ := game.GitOut(dest, "log", "-1", "--format=%s")
	if !strings.HasPrefix(last, "Bring ") {
		return true
	}
	ahead, err := game.GitOut(dest, "rev-list", "--count", "origin/main..HEAD")
	return err != nil || ahead != "0"
}

// progress tells the window what AddGame is doing.
func (a *App) progress(line string) {
	if a.ctx != nil {
		wruntime.EventsEmit(a.ctx, addProgress, line)
	}
}

// gameSource checks that dir is a Godot game not yet in the studio and
// returns its absolute path.
func gameSource(dir, forgeURL string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", fmt.Errorf("choose the game's folder")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(dir, "project.godot")); err != nil {
		return "", fmt.Errorf("%s has no project.godot: choose the folder Godot opens as the project", dir)
	}
	if r := game.RemoteURL(dir); r != "" && game.SameHost(r, forgeURL) {
		return "", fmt.Errorf("this game is already in the studio: open it from Projects")
	}
	return dir, nil
}

// gameFiles lists the files of the game in dir to copy, relative to it and
// with forward slashes: everything except what its own ignore files and the
// studio's .gitignore leave out, Godot's .godot cache, and git's own folder.
// In a git repository the files it tracks count even if now ignored, and
// ones it tracks but were deleted don't.
func gameFiles(dir string) ([]string, error) {
	out, err := lsFiles(dir, "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	if game.IsRepo(dir) {
		tracked, err := game.GitOut(dir, "ls-files", "-z", "--cached")
		if err != nil {
			return nil, fmt.Errorf("could not list the game's files: %v", err)
		}
		out = append(out, strings.Split(tracked, "\x00")...)
	}
	seen := map[string]bool{}
	var files []string
	for _, f := range out {
		switch {
		case f == "", seen[f],
			strings.HasSuffix(f, "/"), // another repository inside: not part of the game
			f == ".godot" || strings.HasPrefix(f, ".godot/"):
			continue
		}
		fi, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(f)))
		if err != nil || !fi.Mode().IsRegular() {
			continue // deleted since it was committed, or a link
		}
		seen[f] = true
		files = append(files, f)
	}
	sort.Strings(files)
	return files, nil
}

// biggest lists the ones over a megabyte, biggest first, at most five.
func biggest(sizes map[string]LeftOut) []LeftOut {
	list := []LeftOut{}
	for _, l := range sizes {
		if l.Bytes >= 1<<20 {
			list = append(list, l)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Bytes > list[j].Bytes })
	if len(list) > 5 {
		list = list[:5]
	}
	return list
}

// ignoreFolders adds the top-level folders the person left out to the
// game's .gitignore, so they stay out of the studio copy later too.
func ignoreFolders(dir string, folders []string) error {
	var lines []string
	for _, f := range folders {
		if f = strings.Trim(f, "/"); f != "" && !strings.ContainsAny(f, "/\\n") {
			lines = append(lines, "/"+f+"/")
		}
	}
	if len(lines) == 0 {
		return nil
	}
	p := filepath.Join(dir, ".gitignore")
	b, err := os.ReadFile(p)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if strings.Contains(string(b), leftOutHeading) {
		return nil // an earlier try added them
	}
	s := strings.TrimRight(string(b), "\r\n") + "\n\n" + leftOutHeading + "\n" + strings.Join(lines, "\n") + "\n"
	return os.WriteFile(p, []byte(strings.TrimLeft(s, "\n")), 0o644)
}

// leftOutHeading starts the folders ignoreFolders adds.
const leftOutHeading = "# left out when the game joined the studio"

// leftOut lists the biggest files and folders the game ignores, which stay
// behind: biggest first, at most five, none under a megabyte, and not the
// .godot cache everyone has.
func leftOut(dir string) ([]LeftOut, error) {
	out, err := lsFiles(dir, "--others", "--ignored", "--exclude-standard", "--directory")
	if err != nil {
		return nil, err
	}
	sizes := map[string]LeftOut{}
	for _, p := range out {
		p = strings.TrimSuffix(p, "/")
		if p == "" || p == ".godot" || strings.HasPrefix(p, ".godot/") {
			continue
		}
		sizes[p] = LeftOut{Path: p, Bytes: diskSize(filepath.Join(dir, filepath.FromSlash(p)))}
	}
	return biggest(sizes), nil
}

// lsFiles runs git ls-files on dir with the studio's .gitignore added to
// the game's own ignore files. dir need not be a repository: a throwaway one
// stands in, so the same rules apply either way.
func lsFiles(dir string, args ...string) ([]string, error) {
	tmp, err := os.MkdirTemp("", "collab-add-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	ignore, err := templates.Game.ReadFile("game/.gitignore")
	if err != nil {
		return nil, err
	}
	studio := filepath.Join(tmp, "studio.gitignore")
	if err := os.WriteFile(studio, ignore, 0o644); err != nil {
		return nil, err
	}

	var cmd []string
	if game.IsRepo(dir) {
		cmd = []string{"-C", dir}
	} else {
		gitDir := filepath.Join(tmp, "git")
		if err := game.GitRun("", "init", "-q", "--bare", gitDir); err != nil {
			return nil, err
		}
		cmd = []string{"--git-dir=" + gitDir, "--work-tree=" + dir}
	}
	cmd = append(cmd, "ls-files", "-z", "--exclude-from="+studio)
	cmd = append(cmd, args...)
	out, err := game.GitOut(dir, cmd...)
	if err != nil {
		return nil, fmt.Errorf("could not list the game's files: %v", err)
	}
	return strings.Split(out, "\x00"), nil
}

// diskSize adds up the files under path (or is the file's own size).
func diskSize(path string) int64 {
	var n int64
	filepath.WalkDir(path, func(_ string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

// copyGame copies files (relative, forward slashes) from src to dest,
// overwriting what is there, and says how far it has got.
func (a *App) copyGame(src, dest string, files []string) error {
	last := time.Time{}
	for i, f := range files {
		if time.Since(last) > 150*time.Millisecond {
			a.progress(fmt.Sprintf("Copying files: %d of %d", i+1, len(files)))
			last = time.Now()
		}
		if err := copyGameFile(filepath.Join(src, filepath.FromSlash(f)), filepath.Join(dest, filepath.FromSlash(f))); err != nil {
			return fmt.Errorf("could not copy %s: %v", f, err)
		}
	}
	return nil
}

// copyGameFile copies one file, making its folder and keeping its mode.
func copyGameFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, fi.Mode().Perm()|0o200)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// adoptGame makes the copied game in dir a studio game: collab's house
// rules replace any the game had for its assistant (kept in GAME.md), the
// git settings gain the studio's, and a new GAME.md is filled in with the
// name, the description and where the game's own design notes are.
func adoptGame(dir, title, description string) error {
	var notes []string
	for _, name := range templates.Rules {
		p := filepath.Join(dir, name)
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		want, _ := templates.Game.ReadFile("game/" + name)
		if bytes.Equal(bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")), want) {
			continue // already collab's
		}
		if s := strings.TrimSpace(string(b)); s != "" && !onlyIncludes(s) {
			notes = append(notes, fmt.Sprintf("### From its %s\n\n%s", name, demoteHeadings(s)))
		}
		if err := os.Remove(p); err != nil {
			return err
		}
	}

	_, hadDoc := os.Stat(filepath.Join(dir, "GAME.md"))
	if _, err := templates.Copy(dir); err != nil {
		return err
	}
	if hadDoc == nil {
		// the game already has a GAME.md: it is the design doc
		if len(notes) == 0 {
			return nil
		}
		return appendNotes(filepath.Join(dir, "GAME.md"), notes)
	}

	doc := filepath.Join(dir, "GAME.md")
	b, err := os.ReadFile(doc)
	if err != nil {
		return err
	}
	idea := description
	if d := designDocs(dir); d != "" {
		idea = strings.TrimSpace(idea + " " + d)
	}
	md := strings.Replace(string(b), "# Game", "# "+title, 1)
	if idea != "" {
		md = strings.Replace(md, "One or two sentences: what the game is and what makes it fun.", idea, 1)
	}
	if scene := godotSetting(dir, "run/main_scene"); scene != "" {
		md = strings.Replace(md, "- Main scene:", "- Main scene: "+scene, 1)
	}
	if err := os.WriteFile(doc, []byte(md), 0o644); err != nil {
		return err
	}
	if len(notes) > 0 {
		return appendNotes(doc, notes)
	}
	return nil
}

// appendNotes adds what the game's own assistant rules said to the end of
// its design doc, so nothing they knew about the game is lost.
func appendNotes(doc string, notes []string) error {
	b, err := os.ReadFile(doc)
	if err != nil {
		return err
	}
	if strings.Contains(string(b), notesHeading) {
		return nil // an earlier try kept them already
	}
	s := strings.TrimRight(string(b), "\r\n") + "\n\n" + notesHeading + "\n\n" +
		"The game had its own instructions for assistants before it joined the studio. collab's rules " +
		"(AGENTS.md) replace them; what they said about this game is kept here.\n\n" +
		strings.Join(notes, "\n\n") + "\n"
	return os.WriteFile(doc, []byte(s), 0o644)
}

// notesHeading starts what appendNotes adds to GAME.md.
const notesHeading = "## Notes for the assistant from before the studio"

// onlyIncludes reports whether a rules file only points at other files,
// like a CLAUDE.md of "@AGENTS.md": nothing of its own to keep.
func onlyIncludes(s string) bool {
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "@") {
			return false
		}
	}
	return true
}

// demoteHeadings moves markdown headings down two levels, to sit under the
// notes section of GAME.md.
func demoteHeadings(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	fence := false
	for i, l := range lines {
		if strings.HasPrefix(l, "```") {
			fence = !fence
		}
		if !fence && strings.HasPrefix(l, "#") {
			lines[i] = "##" + l
		}
	}
	return strings.Join(lines, "\n")
}

// designDocs points at the game's own design notes, if it has any: a
// markdown file at the top named like a design doc, and a docs folder.
func designDocs(dir string) string {
	var said []string
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			n := strings.ToLower(e.Name())
			if !e.IsDir() && strings.HasSuffix(n, ".md") && (strings.Contains(n, "design") || strings.Contains(n, "gdd")) {
				said = append(said, "The full design is in "+e.Name()+".")
				break
			}
		}
	}
	if entries, err := os.ReadDir(filepath.Join(dir, "docs")); err == nil && len(entries) > 0 {
		said = append(said, "More notes and plans are in docs/.")
	}
	return strings.Join(said, " ")
}

// godotSetting reads one setting (like "config/description") from the
// project.godot in dir, unquoted; "" if it isn't there.
func godotSetting(dir, key string) string {
	b, err := os.ReadFile(filepath.Join(dir, "project.godot"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), key+"="); ok {
			return strings.Trim(v, `"`)
		}
	}
	return ""
}

// samePath reports whether a and b are the same folder (ignoring case,
// which Windows and macOS do).
func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}
