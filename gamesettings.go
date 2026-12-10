package main

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"collab/internal/config"
	"collab/internal/forge"
	"collab/internal/game"
	"collab/internal/studio"
)

// ---- game settings: name, description, archiving ----
//
// A game's name is in project.godot (the games list and Godot's window
// show it), at the top of GAME.md, and in its repository's name on the
// server. Renaming changes all three: the files as one change on main, the
// repository through collab-server (members cannot rename one themselves).
// Folders keep their names; copies follow the renamed repository the next
// time collab lists or opens them (followRename).

// GameSettings is what the settings window shows for the open game.
type GameSettings struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Repo        string `json:"repo"`   // the repository on the server
	Folder      string `json:"folder"` // this computer's copy
	Offline     bool   `json:"offline"`
}

// openRepo is the open game's repository on the studio server.
func openRepo(cfg *config.Config) (owner, repo string, err error) {
	if !joined(cfg) {
		return "", "", fmt.Errorf("join the studio server first")
	}
	if cfg.GameDir == "" || cfg.RepoURL == "" {
		return "", "", fmt.Errorf("this game is not on the studio server")
	}
	return forge.SplitRepoURL(cfg.RepoURL)
}

// GameSettings reads the open game's name and description, from the
// server when it can be reached, else from this copy.
func (a *App) GameSettings() (GameSettings, error) {
	cfg := a.snapshot()
	owner, repo, err := openRepo(cfg)
	if err != nil {
		return GameSettings{}, err
	}
	s := GameSettings{Repo: repo, Folder: cfg.GameDir}
	text, _, err := forge.New(cfg.ForgeURL, cfg.Token).GetFile(owner, repo, "project.godot", "main")
	if err != nil {
		s.Offline = true
		s.Name = projectName(cfg.GameDir)
		s.Description = godotSetting(cfg.GameDir, "config/description")
		return s, nil
	}
	s.Name = godotValue(text, "config/name")
	if s.Name == "" {
		s.Name = tidyName(repo)
	}
	s.Description = godotValue(text, "config/description")
	return s, nil
}

// SaveGameSettings renames and describes the open game for everyone. It
// says what happened, for the window to show.
func (a *App) SaveGameSettings(name, description string) (string, error) {
	cfg := a.snapshot()
	owner, repo, err := openRepo(cfg)
	if err != nil {
		return "", err
	}
	name = strings.Join(strings.Fields(name), " ")
	description = strings.Join(strings.Fields(description), " ")
	if name == "" {
		return "", fmt.Errorf("give the game a name")
	}
	newRepo := folderName(name)
	if newRepo == "" {
		return "", fmt.Errorf("the name needs some letters or numbers")
	}

	fc := forge.New(cfg.ForgeURL, cfg.Token)
	info, err := fc.GetRepo(owner, repo)
	if err != nil {
		return "", fmt.Errorf("could not reach the studio server: %v", err)
	}
	if info.Name != "" {
		repo = info.Name // someone renamed it since this copy last looked
	}
	godotText, godotSHA, err := fc.GetFile(owner, repo, "project.godot", "main")
	if err != nil {
		return "", fmt.Errorf("could not read project.godot on the server: %v", err)
	}
	docText, docSHA, err := fc.GetFile(owner, repo, "GAME.md", "main")
	if err != nil {
		return "", fmt.Errorf("could not read GAME.md on the server: %v", err)
	}
	oldName := godotValue(godotText, "config/name")
	oldDesc := godotValue(godotText, "config/description")

	// the repository first: a name another game has stops everything here
	var edit studio.Edit
	if newRepo != repo {
		edit.Name = &newRepo
	}
	if description != info.Description {
		edit.Description = &description
	}
	current, cloneURL := repo, ""
	if edit.Name != nil || edit.Description != nil {
		r, err := studio.EditGame(cfg.ServerURL, cfg.Token, repo, edit)
		if err != nil {
			return "", fmt.Errorf("could not change the game on the server: %v", err)
		}
		current = r.Name
		if edit.Name != nil {
			cloneURL = r.CloneURL
		}
	}

	// then the files, as one change on main
	var files []forge.FileChange
	if godotText != nil {
		if b := setGodotApp(godotText, name, description); !bytes.Equal(b, godotText) {
			files = append(files, forge.FileChange{Path: "project.godot", Content: b, SHA: godotSHA})
		}
	}
	if docText != nil {
		if b := retitleDoc(docText, name, oldDesc, description); !bytes.Equal(b, docText) {
			files = append(files, forge.FileChange{Path: "GAME.md", Content: b, SHA: docSHA})
		}
	}
	renamed := name != oldName && godotText != nil || cloneURL != ""

	var msgs []string
	if cloneURL != "" {
		// this copy follows at once; everyone else's when collab next
		// lists or opens it
		if err := a.pointAt(cfg.GameDir, cloneURL); err != nil {
			msgs = append(msgs, "This copy still points at the old name: "+err.Error())
		}
	}
	if len(files) > 0 {
		subject := "Describe the game"
		if renamed {
			subject = "Rename the game to " + name
		}
		if err := fc.ChangeFiles(owner, current, "main", subject, files); err != nil {
			if cloneURL != "" {
				return "", fmt.Errorf("renamed on the server, but could not update the game's files: %v", err)
			}
			return "", fmt.Errorf("could not save the change: %v", err)
		}
		msgs = append(msgs, a.catchUp(cfg.GameDir))
	}
	if len(files) == 0 && edit.Name == nil && edit.Description == nil {
		return "Nothing changed.", nil
	}
	return strings.TrimSpace("Saved for everyone. " + strings.Join(msgs, " ")), nil
}

// catchUp brings this copy up to date with main when nothing is in the
// way, and says so when something is.
func (a *App) catchUp(dir string) string {
	if b := game.Branch(dir); b != "main" {
		return "Your copy gets it when you next Get updates."
	}
	if dirty, _ := game.IsDirty(dir); dirty {
		return "Your copy gets it when you next Get updates."
	}
	if err := game.GitRun(dir, "pull", "--ff-only", "--quiet"); err != nil {
		return "Your copy gets it when you next Get updates."
	}
	return ""
}

// ArchiveGame takes the open game off everyone's games list. The server
// keeps it, and anyone can restore it from the archived games.
func (a *App) ArchiveGame() error {
	cfg := a.snapshot()
	_, repo, err := openRepo(cfg)
	if err != nil {
		return err
	}
	yes := true
	if _, err := studio.EditGame(cfg.ServerURL, cfg.Token, repo, studio.Edit{Archived: &yes}); err != nil {
		return fmt.Errorf("could not archive the game: %v", err)
	}
	return nil
}

// RestoreGame puts an archived game back on the games list.
func (a *App) RestoreGame(cloneURL string) error {
	cfg := a.snapshot()
	if !joined(cfg) {
		return fmt.Errorf("join the studio server first")
	}
	_, repo, err := forge.SplitRepoURL(cloneURL)
	if err != nil {
		return err
	}
	no := false
	if _, err := studio.EditGame(cfg.ServerURL, cfg.Token, repo, studio.Edit{Archived: &no}); err != nil {
		return fmt.Errorf("could not restore the game: %v", err)
	}
	return nil
}

// followRename points a downloaded game at its repository's new name when
// someone has renamed it: the forge still answers to the old name, with the
// repository as it is now. It returns the URL the copy now uses, or "" when
// nothing changed or the server could not be asked.
func (a *App) followRename(dir string) string {
	cfg := a.snapshot()
	old := game.RemoteURL(dir)
	if old == "" || !joined(cfg) || !game.SameHost(old, cfg.ForgeURL) {
		return ""
	}
	owner, repo, err := forge.SplitRepoURL(old)
	if err != nil {
		return ""
	}
	r, err := forge.New(cfg.ForgeURL, cfg.Token).GetRepo(owner, repo)
	if err != nil || r.CloneURL == "" || repoKey(r.CloneURL) == repoKey(old) {
		return ""
	}
	if err := a.pointAt(dir, r.CloneURL); err != nil {
		return ""
	}
	return r.CloneURL
}

// pointAt sets a copy's origin, and the task board's repository when it is
// the open game.
func (a *App) pointAt(dir, cloneURL string) error {
	if err := game.GitRun(dir, "remote", "set-url", "origin", cloneURL); err != nil {
		return err
	}
	if !samePath(dir, a.snapshot().GameDir) {
		return nil
	}
	return a.change(func(cfg *config.Config) { game.SyncRepo(cfg) })
}

// godotValue reads one setting (like "config/name") from project.godot's
// text, unquoted; "" if it isn't there.
func godotValue(text []byte, key string) string {
	for _, line := range strings.Split(string(text), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), key+"="); ok {
			if s, err := strconv.Unquote(v); err == nil {
				return s
			}
			return strings.Trim(v, `"`)
		}
	}
	return ""
}

// setGodotApp sets config/name and config/description in project.godot's
// [application] section: description is added after the name when new,
// and taken out when empty. Everything else stays as it was.
func setGodotApp(text []byte, name, description string) []byte {
	nl := "\n"
	if bytes.Contains(text, []byte("\r\n")) {
		nl = "\r\n"
	}
	lines := strings.Split(strings.ReplaceAll(string(text), "\r\n", "\n"), "\n")
	nameLine := "config/name=" + strconv.Quote(name)
	descLine := "config/description=" + strconv.Quote(description)

	app, nameAt, descAt := -1, -1, -1
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") {
			if app >= 0 {
				break // past [application]
			}
			if t == "[application]" {
				app = i
			}
			continue
		}
		if app < 0 {
			continue
		}
		switch {
		case strings.HasPrefix(t, "config/name="):
			nameAt = i
		case strings.HasPrefix(t, "config/description="):
			descAt = i
		}
	}

	if app < 0 {
		// no [application] section: add one at the end
		for len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		lines = append(lines, "", "[application]", "", nameLine)
		if description != "" {
			lines = append(lines, descLine)
		}
		return []byte(strings.Join(lines, nl) + nl)
	}

	if nameAt >= 0 {
		lines[nameAt] = nameLine
	} else {
		// right after the header and its blank line, as Godot writes it
		at := app + 1
		if at < len(lines) && strings.TrimSpace(lines[at]) == "" {
			at++
		}
		lines = insert(lines, at, nameLine)
		nameAt = at
		if descAt >= at {
			descAt++
		}
	}
	switch {
	case descAt >= 0 && description == "":
		lines = append(lines[:descAt], lines[descAt+1:]...)
	case descAt >= 0:
		lines[descAt] = descLine
	case description != "":
		lines = insert(lines, nameAt+1, descLine)
	}
	return []byte(strings.Join(lines, nl))
}

func insert(lines []string, at int, line string) []string {
	lines = append(lines, "")
	copy(lines[at+1:], lines[at:])
	lines[at] = line
	return lines
}

// retitleDoc puts the game's name in GAME.md's first heading, and swaps
// the old description for the new one where it appears word for word
// (the new-game screen puts it there).
func retitleDoc(doc []byte, name, oldDesc, newDesc string) []byte {
	s := string(doc)
	for i := 0; i < len(s); {
		end := strings.IndexByte(s[i:], '\n')
		if end < 0 {
			end = len(s) - i
		}
		line := strings.TrimRight(s[i:i+end], "\r")
		if strings.HasPrefix(line, "# ") {
			s = s[:i] + "# " + name + s[i+len(line):]
			break
		}
		i += end + 1
	}
	if oldDesc != "" && newDesc != "" && oldDesc != newDesc {
		s = strings.Replace(s, oldDesc, newDesc, 1)
	}
	return []byte(s)
}
