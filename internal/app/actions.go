package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"collab/internal/config"
	"collab/internal/forge"
	"collab/internal/game"
	"collab/internal/shortcut"
	"collab/internal/terminal"
	"collab/templates"
)

// ---- what this computer still needs ----

// Needs lists programs the app depends on that are missing.
type Needs struct {
	Git bool `json:"git"` // git is not installed
	LFS bool `json:"lfs"` // git is, but Git LFS (which carries the art) is not
}

// Requirements checks for git and Git LFS (Godot and the assistant install
// themselves), switching LFS on if it is installed but not yet on.
func (a *App) Requirements() Needs {
	// a program installed while the app is open is not on its PATH yet
	os.Setenv("PATH", game.PathWithExtras())
	if !game.Installed("git") {
		return Needs{Git: true}
	}
	return Needs{LFS: !game.LFSReady()}
}

// needLFS refuses to download or upload a game without Git LFS: git would
// upload its art as plain files, or download pointers instead of the art.
func needLFS() error {
	if !game.LFSReady() {
		return fmt.Errorf("Git LFS is missing: open Setup (the menu in the top right corner) to install it")
	}
	return nil
}

// InstallGit gets git onto this computer the usual way for its system: winget
// on Windows, Apple's command line tools on macOS, the package manager on
// Linux, each in a window the person can watch (sudo asks for a password
// there). Without any of those it opens the download page. The person presses
// "Check again" in the app once it finishes.
func (a *App) InstallGit() (string, error) {
	const done = "Git is installed. You can close this window and press Check again in collab."
	var line string
	switch runtime.GOOS {
	case "windows":
		if game.Installed("winget") {
			line = "winget install --id Git.Git -e --source winget --accept-package-agreements --accept-source-agreements" +
				" && echo. && echo " + done
		}
	case "darwin":
		// shows Apple's own installer dialog; git comes with the tools
		if err := exec.Command("xcode-select", "--install").Start(); err == nil {
			return "macOS is asking to install its command line tools, which include Git. When they finish, press Check again.", nil
		}
	default:
		// git-lfs too: Linux packages leave it out of git
		if cmd := linuxInstall("git git-lfs"); cmd != "" {
			line = cmd + " && git lfs install && echo && echo '" + done + "'"
		}
	}
	if line == "" {
		if a.ctx != nil {
			page := map[string]string{"windows": "win", "darwin": "mac"}[runtime.GOOS]
			if page == "" {
				page = "linux"
			}
			wruntime.BrowserOpenURL(a.ctx, "https://git-scm.com/download/"+page)
		}
		return "Opened the Git download page. Install it, then press Check again.", nil
	}
	home, _ := os.UserHomeDir()
	if err := terminal.Open(home, line, os.Environ(), a.snapshot().Terminal); err != nil {
		return "", err
	}
	return "Installing Git in a new window. When it says it is done, press Check again.", nil
}

// InstallLFS gets Git LFS onto a computer whose git came without it (Apple's
// command line tools, most Linux packages, some Windows installs), the same
// way InstallGit gets git: winget, Homebrew or the package manager in a
// window, else the download page.
func (a *App) InstallLFS() (string, error) {
	const done = "Git LFS is installed. You can close this window and press Check again in collab."
	var line string
	switch runtime.GOOS {
	case "windows":
		if game.Installed("winget") {
			line = "winget install --id GitHub.GitLFS -e --source winget --accept-package-agreements --accept-source-agreements" +
				" && echo. && echo " + done
		}
	case "darwin":
		if game.Installed("brew") {
			line = "brew install git-lfs && git lfs install && echo && echo '" + done + "'"
		}
	default:
		if cmd := linuxInstall("git-lfs"); cmd != "" {
			line = cmd + " && git lfs install && echo && echo '" + done + "'"
		}
	}
	if line == "" {
		if a.ctx != nil {
			wruntime.BrowserOpenURL(a.ctx, "https://git-lfs.com")
		}
		return "Opened the Git LFS download page. Install it, then press Check again.", nil
	}
	home, _ := os.UserHomeDir()
	if err := terminal.Open(home, line, os.Environ(), a.snapshot().Terminal); err != nil {
		return "", err
	}
	return "Installing Git LFS in a new window. When it says it is done, press Check again.", nil
}

// linuxInstall is the command that installs packages (space-separated) with
// whichever package manager this Linux has, or "" without a known one.
func linuxInstall(packages string) string {
	for _, pm := range []struct{ bin, cmd string }{
		{"apt-get", "sudo apt-get install -y "},
		{"dnf", "sudo dnf install -y "},
		{"pacman", "sudo pacman -S --needed --noconfirm "},
		{"zypper", "sudo zypper install -y "},
		{"apk", "sudo apk add "},
	} {
		if game.Installed(pm.bin) {
			return pm.cmd + packages
		}
	}
	return ""
}

// ---- starting a new game ----

// NewGame starts a new game on the studio server: a repository everyone
// there can see, downloaded into the dev folder with the templates as its
// first change, then opened. description says what the game is; kind is
// "2d" or "3d".
func (a *App) NewGame(name, description, kind string) (Project, error) {
	cfg := a.snapshot()
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind != "2d" && kind != "3d" {
		return Project{}, fmt.Errorf("pick 2D or 3D")
	}
	if !joined(cfg) {
		return Project{}, fmt.Errorf("join the studio server first")
	}
	if cfg.DevDir == "" {
		return Project{}, fmt.Errorf("finish setup first")
	}
	if err := needLFS(); err != nil {
		return Project{}, err
	}
	folder := folderName(name)
	if folder == "" {
		return Project{}, fmt.Errorf("give the game a name")
	}
	dir := filepath.Join(cfg.DevDir, folder)
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return Project{}, fmt.Errorf("%s already exists and is not empty", dir)
	}
	title := strings.TrimSpace(name)
	description = strings.TrimSpace(description)

	// create the repository on the server, download it, add the templates
	// and send them back as the first change
	summary := description
	if summary == "" {
		summary = title
	}
	repo, err := forge.New(cfg.ForgeURL, cfg.Token).CreateOrgRepo(cfg.Org, folder, summary)
	if err != nil {
		return Project{}, fmt.Errorf("could not create the game on the server: %v", err)
	}
	if err := game.GitRun(cfg.DevDir, "clone", repo.CloneURL, dir); err != nil {
		return Project{}, fmt.Errorf("created the game, but could not download it: %v", err)
	}
	if err := a.studioSettings(dir); err != nil {
		return Project{}, err
	}
	if _, err := templates.Copy(dir); err != nil {
		return Project{}, err
	}
	if err := startGame(dir, title, description, kind); err != nil {
		return Project{}, err
	}
	if err := game.GitRun(dir, "add", "-A"); err != nil {
		return Project{}, err
	}
	if err := game.GitRun(dir, "commit", "-q", "-m", "Start "+title); err != nil {
		return Project{}, fmt.Errorf("could not save the starter files: %v", err)
	}
	if err := game.GitRun(dir, "push", "-q", "origin", "HEAD"); err != nil {
		return Project{}, fmt.Errorf("could not upload the starter files: %v", err)
	}
	return a.opened(dir, repo.CloneURL)
}

// startGame fills in what the new-game screen asked: the name, description
// and 2D/3D go into the design doc every assistant reads first, and a
// Godot project with that name is set up for the kind of game.
func startGame(dir, title, description, kind string) error {
	doc := filepath.Join(dir, "GAME.md")
	b, err := os.ReadFile(doc)
	if err != nil {
		return err
	}
	idea := "A " + strings.ToUpper(kind) + " game."
	if description != "" {
		idea += " " + description
	}
	md := strings.Replace(string(b), "# Game", "# "+title, 1)
	md = strings.Replace(md, "One or two sentences: what the game is and what makes it fun.", idea, 1)
	if err := os.WriteFile(doc, []byte(md), 0o644); err != nil {
		return err
	}

	proj := filepath.Join(dir, "project.godot")
	if _, err := os.Stat(proj); err == nil {
		return nil // the repository already has one
	}
	settings := godot3D
	if kind == "2d" {
		settings = godot2D
	}
	desc := ""
	if description != "" {
		desc = fmt.Sprintf("config/description=%q\n", description)
	}
	text := fmt.Sprintf(godotProject, fmt.Sprintf("config/name=%q\n", title)+desc, settings)
	return os.WriteFile(proj, []byte(text), 0o644)
}

// godotProject is a new project.godot: the application settings, then the
// settings for a 2D or 3D game.
const godotProject = `; Engine configuration file.

config_version=5

[application]

%s%s`

// 2D: the window scales the canvas, and the lighter renderer.
const godot2D = `
[display]

window/stretch/mode="canvas_items"

[rendering]

renderer/rendering_method="gl_compatibility"
`

// 3D: the full renderer.
const godot3D = `
[rendering]

renderer/rendering_method="forward_plus"
`

// studioSettings sets up git in a studio game folder. Commits there, by the
// app or the assistant, show the person's studio name and account, not
// whatever git is set to globally on this computer; and pushes check the
// server's art locks first.
func (a *App) studioSettings(dir string) error {
	if err := game.VerifyLocks(dir); err != nil {
		return fmt.Errorf("could not switch on lock checks in %s: %v", dir, err)
	}
	cfg := a.snapshot()
	if cfg.ForgeUser == "" {
		return nil
	}
	name := cfg.Name
	if name == "" {
		name = cfg.ForgeUser
	}
	if err := game.SetIdentity(dir, name, cfg.ForgeUser+"@collab.local"); err != nil {
		return fmt.Errorf("could not set who commits in %s: %v", dir, err)
	}
	return nil
}

// opened makes dir the current game, pointing the task board and
// submitting at its repository.
func (a *App) opened(dir, cloneURL string) (Project, error) {
	err := a.change(func(cfg *config.Config) {
		cfg.GameDir = dir
		game.SyncRepo(cfg)
	})
	if err != nil {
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
	Body   string `json:"body"`  // a suggested description: the changes, when several
}

// SubmitState checks whether the open game has work ready to send.
func (a *App) SubmitState() SubmitInfo {
	cfg := a.snapshot()
	s := SubmitInfo{}
	switch {
	case !game.IsRepo(cfg.GameDir):
		s.Reason = "This folder is not a studio game."
	case cfg.ForgeURL == "" || cfg.RepoURL == "" || cfg.Token == "":
		s.Reason = "This folder is not a studio game, so there is nowhere to send it."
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
		subjects := unsent(cfg.GameDir)
		if len(subjects) == 0 {
			s.Reason = "Nothing new to send: everything on this branch is already in the game."
			break
		}
		s.Can = true
		s.Title, s.Body = suggestSubmit(s.Branch, subjects)
	}
	return s
}

// unsent lists the subjects of the commits on the current branch that main
// doesn't have yet, newest first: what SUBMIT would send.
func unsent(dir string) []string {
	base := "main"
	if _, err := game.GitOut(dir, "rev-parse", "--verify", "--quiet", "origin/main"); err == nil {
		base = "origin/main"
	}
	out, err := game.GitOut(dir, "log", "--no-merges", "--format=%s", base+"..HEAD")
	if err != nil {
		return nil
	}
	var subjects []string
	for _, s := range strings.Split(out, "\n") {
		if s = strings.TrimSpace(s); s != "" {
			subjects = append(subjects, s)
		}
	}
	return subjects
}

// suggestSubmit drafts the title and description of a submission from the
// commits it would send. A branch can hold several tasks' work, or part of
// one, so it is described by what changed, not by a task: one commit gives
// its own subject; several are listed, under the branch name.
func suggestSubmit(branch string, subjects []string) (title, body string) {
	switch len(subjects) {
	case 0:
		return branch, ""
	case 1:
		return subjects[0], ""
	}
	lines := make([]string, len(subjects))
	for i, s := range subjects {
		lines[len(subjects)-1-i] = "- " + s // oldest first
	}
	return branch, strings.Join(lines, "\n")
}

// Submit uploads the current branch, opens a pull request and merges it
// into main: everything committed on the branch, whatever tasks it covers.
// It leaves the task board alone; the assistant closes a task when its
// work is finished.
func (a *App) Submit(title, body string) (string, error) {
	msg, _, err := a.submit(title, body)
	return msg, err
}

// submit is Submit, also saying whether the work was merged: false with no
// error means it was sent but waits for review.
func (a *App) submit(title, body string) (string, bool, error) {
	msg, err := a.send(title, body)
	if err != nil {
		return "", false, err
	}
	return msg, !strings.HasPrefix(msg, sentUnmerged), nil
}

// sentUnmerged starts Submit's message when the merge failed.
const sentUnmerged = "Sent, but"

func (a *App) send(title, body string) (string, error) {
	st := a.SubmitState()
	if !st.Can {
		return "", fmt.Errorf("%s", st.Reason)
	}
	cfg := a.snapshot()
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
	// A review may already be open from an earlier SUBMIT that could not
	// merge; the push above updated it, so merge that one.
	pr, err := client.OpenPR(owner, repo, st.Branch, "main")
	if err == nil && pr == nil {
		pr, err = client.CreatePR(owner, repo, title, st.Branch, "main", strings.TrimSpace(body))
	}
	if err != nil {
		return "", fmt.Errorf("could not open the review: %v", err)
	}
	if err := client.MergePR(owner, repo, pr.Index); err != nil {
		return fmt.Sprintf(sentUnmerged+" it could not be merged automatically (%v). It is waiting for review: %s", err, pr.URL), nil
	}

	msg := "Sent and merged into the game."
	if err := game.GitRun(cfg.GameDir, "checkout", "main"); err == nil {
		if err := game.GitRun(cfg.GameDir, "pull", "--ff-only", "--quiet"); err != nil {
			msg += " Your copy could not update: " + err.Error()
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
	return a.change(func(cfg *config.Config) { cfg.Name = name })
}

// ---- desktop shortcut ----

// HasShortcut reports whether the desktop already has a collab shortcut.
func (a *App) HasShortcut() bool {
	p, err := shortcut.Path()
	if err != nil {
		return true // nowhere to put one; don't offer
	}
	_, err = os.Stat(p)
	return err == nil
}

// AddShortcut puts a shortcut to this program on the desktop.
func (a *App) AddShortcut() error {
	p, err := shortcut.Path()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return shortcut.Make(p, exe)
}
