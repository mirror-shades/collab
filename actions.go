package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"collab/internal/forge"
	"collab/internal/game"
	"collab/internal/tasks"
	"collab/templates"
)

// ---- what this computer still needs ----

// Needs lists programs the app depends on that are missing.
type Needs struct {
	Git bool `json:"git"` // git is not installed
}

// Requirements checks for git (Godot and the assistant install themselves).
func (a *App) Requirements() Needs {
	// a program installed while the app is open is not on its PATH yet
	os.Setenv("PATH", game.PathWithExtras())
	return Needs{Git: !game.Installed("git")}
}

// InstallGit opens a window that installs git with winget. The person
// presses "Check again" in the app once it finishes.
func (a *App) InstallGit() (string, error) {
	if !game.Installed("winget") {
		if a.ctx != nil {
			wruntime.BrowserOpenURL(a.ctx, "https://git-scm.com/download/win")
		}
		return "Opened the Git download page. Run the installer, then press Check again.", nil
	}
	line := "winget install --id Git.Git -e --source winget --accept-package-agreements --accept-source-agreements" +
		" && echo. && echo Git is installed. You can close this window and press Check again in collab."
	home, _ := os.UserHomeDir()
	if err := openTerminal(home, line, os.Environ()); err != nil {
		return "", err
	}
	return "Installing Git in a new window. When it says it is done, press Check again.", nil
}

// ---- starting a new game ----

// NewGame starts a new game. On a server it becomes a repository there
// that everyone can see; otherwise it is a folder on this computer. Either
// way it gets the templates and version control, then opens.
func (a *App) NewGame(name string) (Project, error) {
	cfg := a.config()
	if cfg.DevDir == "" {
		return Project{}, fmt.Errorf("finish setup first")
	}
	folder := folderName(name)
	if folder == "" {
		return Project{}, fmt.Errorf("give the game a name")
	}
	dir := filepath.Join(cfg.DevDir, folder)
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return Project{}, fmt.Errorf("%s already exists and is not empty", dir)
	}

	if joined(cfg) {
		return a.newServerGame(strings.TrimSpace(name), folder, dir)
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Project{}, fmt.Errorf("could not create %s: %v", dir, err)
	}
	if _, err := templates.Copy(dir); err != nil {
		return Project{}, err
	}
	if !game.IsRepo(dir) {
		if err := game.GitRun(dir, "init", "-b", "main"); err != nil {
			return Project{}, fmt.Errorf("could not start version control: %v", err)
		}
	}
	return a.opened(dir, "")
}

// newServerGame creates the repository on the server, downloads it, adds
// the templates and sends them back as the first change.
func (a *App) newServerGame(title, folder, dir string) (Project, error) {
	cfg := a.config()
	repo, err := forge.New(cfg.ForgeURL, cfg.Token).CreateOrgRepo(cfg.Org, folder, title)
	if err != nil {
		return Project{}, fmt.Errorf("could not create the game on the server: %v", err)
	}
	if err := game.GitRun(cfg.DevDir, "clone", repo.CloneURL, dir); err != nil {
		return Project{}, fmt.Errorf("created the game, but could not download it: %v", err)
	}
	if _, err := templates.Copy(dir); err != nil {
		return Project{}, err
	}
	if err := game.GitRun(dir, "add", "-A"); err != nil {
		return Project{}, err
	}
	commit := []string{"commit", "-q", "-m", "Start " + title}
	if out, _ := game.GitOut(dir, "config", "user.name"); out == "" {
		// git refuses to commit without a name; use the one from setup
		commit = append([]string{"-c", "user.name=" + a.name(), "-c", "user.email=" + cfg.ForgeUser + "@collab.local"}, commit...)
	}
	if err := game.GitRun(dir, commit...); err != nil {
		return Project{}, fmt.Errorf("could not save the starter files: %v", err)
	}
	if err := game.GitRun(dir, "push", "-q", "origin", "HEAD"); err != nil {
		return Project{}, fmt.Errorf("could not upload the starter files: %v", err)
	}
	return a.opened(dir, repo.CloneURL)
}

// opened makes dir the current game.
func (a *App) opened(dir, cloneURL string) (Project, error) {
	cfg := a.config()
	cfg.GameDir = dir
	game.SyncRepo(cfg)
	if err := cfg.Save(); err != nil {
		return Project{}, err
	}
	return Project{Name: projectName(dir), Dir: dir, CloneURL: cloneURL}, nil
}

// folderName turns "My Cool Game" into "my_cool_game".
func folderName(name string) string {
	var b strings.Builder
	under := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			under = false
		case !under && b.Len() > 0:
			b.WriteByte('_')
			under = true
		}
	}
	return strings.TrimSuffix(b.String(), "_")
}

// ---- sending work to the team ----

// SubmitInfo tells the window whether there is anything to submit.
type SubmitInfo struct {
	Can    bool   `json:"can"`
	Reason string `json:"reason"` // why not, when Can is false
	Branch string `json:"branch"`
	Title  string `json:"title"` // a suggested title
}

// SubmitState checks whether the open game has work ready to send.
func (a *App) SubmitState() SubmitInfo {
	cfg := a.config()
	s := SubmitInfo{}
	switch {
	case !game.IsRepo(cfg.GameDir):
		s.Reason = "This game is only on this computer."
	case cfg.ForgeURL == "" || cfg.RepoURL == "" || cfg.Token == "":
		s.Reason = "This game is only on this computer, so there is no one to send it to."
	default:
		s.Branch = game.Branch(cfg.GameDir)
		if s.Branch == "" || s.Branch == "main" || s.Branch == "master" {
			s.Reason = "Nothing to send yet: press BUILD and let your assistant make the change."
			break
		}
		if dirty, _ := game.IsDirty(cfg.GameDir); dirty {
			s.Reason = "There are unsaved changes. Ask your assistant to commit them first."
			break
		}
		s.Can = true
		s.Title = s.Branch
		if cfg.TaskID != "" {
			for _, t := range a.Tasks() {
				if t.ID == cfg.TaskID {
					s.Title = t.Title
				}
			}
		}
	}
	return s
}

// Submit uploads the current branch, opens a pull request, merges it and
// marks the task done.
func (a *App) Submit(title, body string) (string, error) {
	st := a.SubmitState()
	if !st.Can {
		return "", fmt.Errorf("%s", st.Reason)
	}
	cfg := a.config()
	title = strings.TrimSpace(title)
	if title == "" {
		title = st.Branch
	}
	owner, repo, err := forge.SplitRepoURL(cfg.RepoURL)
	if err != nil {
		return "", err
	}
	client := forge.New(cfg.ForgeURL, cfg.Token)

	if err := game.GitRun(cfg.GameDir, "push", "-u", "origin", st.Branch); err != nil {
		return "", fmt.Errorf("could not upload the change: %v", err)
	}
	pr, err := client.CreatePR(owner, repo, title, st.Branch, "main", strings.TrimSpace(body))
	if err != nil {
		return "", fmt.Errorf("could not open the review: %v", err)
	}
	if err := client.MergePR(owner, repo, pr.Index); err != nil {
		return fmt.Sprintf("Sent, but it could not be merged automatically (%v). It is waiting for review: %s", err, pr.URL), nil
	}

	msg := "Sent and merged into the game."
	if err := game.GitRun(cfg.GameDir, "checkout", "main"); err == nil {
		if err := game.GitRun(cfg.GameDir, "pull", "--ff-only", "--quiet"); err != nil {
			msg += " Your copy could not update: " + err.Error()
		}
	}
	if cfg.TaskID != "" {
		if err := tasks.Complete(cfg, cfg.TaskID, title); err != nil {
			msg += " The task could not be marked done: " + err.Error()
		} else {
			cfg.TaskID = ""
			_ = cfg.Save()
			msg += " Task marked done."
		}
	}
	return msg, nil
}

// ---- your name ----

// SetName changes the name shown on the board for new tasks and comments.
func (a *App) SetName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("type your name")
	}
	cfg := a.config()
	cfg.Name = name
	return cfg.Save()
}

// ---- desktop shortcut ----

// HasShortcut reports whether the desktop already has a collab shortcut.
func (a *App) HasShortcut() bool {
	p, err := shortcutPath()
	if err != nil {
		return true // nowhere to put one; don't offer
	}
	_, err = os.Stat(p)
	return err == nil
}

// AddShortcut puts a shortcut to this program on the desktop.
func (a *App) AddShortcut() error {
	p, err := shortcutPath()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return makeShortcut(p, exe)
}
