package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"collab/internal/config"
	"collab/internal/forge"
	"collab/internal/game"
	"collab/internal/join"
	"collab/internal/tasks"
	"collab/internal/terminal"
	"collab/templates"
)

// App is the window's backend, bound to the frontend as window.go.app.App.
//
// Wails calls each bound method on its own goroutine, and the window calls
// several at once, so the shared config is only touched under mu: work that
// reads it (often over the network) takes a copy with snapshot, and changes
// go through change, which also saves it. Never hold mu across a forge call:
// a forge call can end up in refreshToken, which takes mu itself.
type App struct {
	ctx context.Context

	mu  sync.Mutex
	cfg *config.Config // nil until first used; guarded by mu
	// cfgTime is the config file's time when cfg was read or last saved,
	// so a change another process saved (a `collab` command the assistant
	// ran, or the window) is read again. fromDisk is false for a cfg set
	// by hand (tests), which is then never read again. Guarded by mu.
	cfgTime  time.Time
	fromDisk bool

	// pinned is set for a `collab` command (agentcmd.go): it works on
	// pinGame, the game the assistant is in, whatever the window has
	// open, and saving the config keeps the window's open game (disk).
	pinned  bool
	pinGame string
	disk    struct{ GameDir, RepoURL, TaskID string }

	refreshMu sync.Mutex // one token refresh at a time; taken before mu

	say func(line string) // progress for a `collab` command; the window hears events instead
}

func (a *App) Startup(ctx context.Context) {
	a.ctx = ctx
	// pick up programs installed into folders that are not on PATH yet
	os.Setenv("PATH", game.PathWithExtras())
	a.snapshot() // load the config now rather than on the first call
	forge.Refresh = a.refreshToken
	go cleanUpUpdate()
}

// refreshToken asks the join server for a new token when the forge
// refuses old for a missing scope: people who joined before the app
// needed that scope keep working without joining again.
func (a *App) refreshToken(old string) (string, error) {
	a.refreshMu.Lock()
	defer a.refreshMu.Unlock()

	cfg := a.snapshot()
	if cfg.Token != "" && cfg.Token != old {
		return cfg.Token, nil // another request already refreshed it
	}
	if cfg.ServerURL == "" || cfg.ForgeUser == "" {
		return "", fmt.Errorf("this computer did not join with an invite")
	}
	resp, err := join.Refresh(cfg.ServerURL, cfg.ForgeUser, old)
	if err != nil {
		return "", err
	}
	if err := game.ConfigureCredentials(resp.ForgeURL, resp.User, resp.Token); err != nil {
		return "", fmt.Errorf("could not store git credentials: %v", err)
	}
	err = a.change(func(cfg *config.Config) {
		cfg.Token = resp.Token
		cfg.ForgeURL = resp.ForgeURL
		if resp.Org != "" {
			cfg.Org = resp.Org
		}
	})
	if err != nil {
		return "", err
	}
	return resp.Token, nil
}

// loaded is the shared config, read from disk on first use and again
// whenever another process has saved it since. Each process keeps its own
// open game. a.mu must be held.
func (a *App) loaded() *config.Config {
	if a.cfg != nil && (!a.fromDisk || a.cfgTime.Equal(configTime())) {
		return a.cfg
	}
	cfg, err := config.Load()
	if err != nil {
		if a.cfg == nil {
			a.cfg = &config.Config{}
		}
		return a.cfg
	}
	a.cfgTime, a.fromDisk = configTime(), true
	a.disk.GameDir, a.disk.RepoURL, a.disk.TaskID = cfg.GameDir, cfg.RepoURL, cfg.TaskID
	switch {
	case a.pinned:
		cfg.GameDir = a.pinGame
		game.SyncRepo(cfg)
	case a.cfg != nil && a.cfg.GameDir == cfg.GameDir && a.cfg.ForgeURL == cfg.ForgeURL:
		cfg.RepoURL = a.cfg.RepoURL // already worked out; spare asking git
	default:
		game.SyncRepo(cfg)
	}
	a.cfg = cfg
	return cfg
}

// configTime is when the config file last changed; zero when it can't be
// read.
func configTime() time.Time {
	p, err := config.Path()
	if err != nil {
		return time.Time{}
	}
	fi, err := os.Stat(p)
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}

// snapshot returns a copy of the config, safe to read and pass around
// without the lock. Changes to it are not kept: use change for those.
func (a *App) snapshot() *config.Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	c := *a.loaded() // only strings: a full copy
	return &c
}

// change applies fn to the shared config and saves it. fn must not call
// back into the App.
func (a *App) change(fn func(cfg *config.Config)) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	cfg := a.loaded()
	fn(cfg)
	save := cfg
	if a.pinned {
		// a command works on its own game; the window's stays open
		c := *cfg
		c.GameDir, c.RepoURL, c.TaskID = a.disk.GameDir, a.disk.RepoURL, a.disk.TaskID
		save = &c
	}
	if err := save.Save(); err != nil {
		return err
	}
	a.cfgTime, a.fromDisk = configTime(), true
	return nil
}

// personName is who the person is on the task board.
func personName(cfg *config.Config) string {
	if cfg.Name != "" {
		return cfg.Name
	}
	if u, err := user.Current(); err == nil {
		n := u.Username
		if i := strings.LastIndexAny(n, `\/`); i >= 0 {
			n = n[i+1:]
		}
		return n
	}
	return "someone"
}

// ---- setup ----

// Setup is what the setup screen shows.
type Setup struct {
	Tools      []game.Tool `json:"tools"`
	Harness    string      `json:"harness"`
	Terminal   string      `json:"terminal"` // optional: the terminal BUILD opens in
	DevDir     string      `json:"devDir"`
	Configured bool        `json:"configured"`
	Joined     bool        `json:"joined"` // has an account on the studio server
	Server     string      `json:"server"` // its host
	Name       string      `json:"name"`   // the person's name
	Invite     string      `json:"invite"` // a code entered but not yet redeemed
}

// GetSetup returns the current choices, with defaults filled in.
func (a *App) GetSetup() Setup {
	cfg := a.snapshot()
	_, known := game.ToolByID(cfg.Harness)
	s := Setup{
		Tools:      game.Tools(),
		Harness:    cfg.Harness,
		Terminal:   cfg.Terminal,
		DevDir:     cfg.DevDir,
		Configured: joined(cfg) && known && cfg.DevDir != "",
		Joined:     joined(cfg),
		Name:       personName(cfg),
		Invite:     cfg.Invite,
	}
	if u, err := url.Parse(cfg.ForgeURL); err == nil {
		s.Server = u.Host
	}
	if !known {
		s.Harness = "claude"
	}
	if s.DevDir == "" {
		if cfg.GameDir != "" {
			s.DevDir = filepath.Dir(cfg.GameDir)
		} else if home, err := os.UserHomeDir(); err == nil {
			s.DevDir = filepath.Join(home, "game_dev")
		}
	}
	return s
}

// CheckInvite asks the server whether an invite code would be accepted,
// without using it up, so a mistyped code is caught on the code screen
// rather than after setup. A server too old to say lets the code through:
// joining still checks it.
func (a *App) CheckInvite(invite string) error {
	invite = strings.TrimSpace(invite)
	if invite == "" {
		return fmt.Errorf("type your invite code")
	}
	fallback := a.snapshot().ServerURL
	if fallback == "" {
		fallback = StudioServer
	}
	server, code, err := join.ParseInvite(invite, fallback)
	if err != nil {
		return err
	}
	err = join.Check(server, code)
	switch {
	case err == nil, errors.Is(err, join.ErrOldServer):
		return nil
	case strings.Contains(err.Error(), "invalid invite"):
		return fmt.Errorf("that invite code isn't valid: it may be mistyped, used or expired")
	case strings.Contains(err.Error(), "too many attempts"):
		return fmt.Errorf("too many tries: wait a few minutes, then try again")
	}
	return fmt.Errorf("could not reach the server to check the code: %v", err)
}

// SaveInvite remembers an invite code until setup redeems it, so closing
// the app between the code screen and Setup doesn't lose it. "" forgets it.
func (a *App) SaveInvite(code string) error {
	return a.change(func(cfg *config.Config) { cfg.Invite = strings.TrimSpace(code) })
}

// ChooseFolder opens the system folder picker.
func (a *App) ChooseFolder(start string) (string, error) {
	if a.ctx == nil {
		return "", fmt.Errorf("no window")
	}
	return wruntime.OpenDirectoryDialog(a.ctx, wruntime.OpenDialogOptions{
		Title:            "Choose your dev folder",
		DefaultDirectory: existingDir(start),
	})
}

// existingDir walks up from dir to the nearest folder that exists, because
// the folder dialog refuses to open on one that doesn't (the suggested dev
// folder is only created when setup is saved). "" if none does.
func existingDir(dir string) string {
	dir = strings.TrimSpace(dir)
	for dir != "" {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

// SaveSetup stores the assistant, the terminal BUILD opens it in (optional)
// and the dev folder.
func (a *App) SaveSetup(harness, devDir, terminal string) error {
	devDir = strings.TrimSpace(devDir)
	if devDir == "" {
		return fmt.Errorf("choose a dev folder")
	}
	if err := os.MkdirAll(devDir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %v", devDir, err)
	}
	t, ok := game.ToolByID(harness)
	if !ok {
		return fmt.Errorf("unknown assistant %q", harness)
	}
	return a.change(func(cfg *config.Config) {
		cfg.Harness = t.ID
		cfg.Terminal = strings.TrimSpace(terminal)
		cfg.DevDir = devDir
	})
}

// ---- projects ----

// Project is one studio game: a repository on the server, and its folder
// here once downloaded.
type Project struct {
	Name        string `json:"name"`
	Dir         string `json:"dir"` // "" until it is downloaded
	CloneURL    string `json:"cloneUrl"`
	Description string `json:"description"`
	Update      bool   `json:"update"` // downloaded copy is behind the server
}

// Library is the projects screen: every game on the studio server.
type Library struct {
	Games   []Project `json:"games"`
	Joined  bool      `json:"joined"`  // this computer has joined a server
	Server  string    `json:"server"`  // its host, for display
	Problem string    `json:"problem"` // why the server's games are missing
	// Archived games are off the list until someone restores them.
	Archived []Project `json:"archived"`
}

// Projects lists every game on the studio server, with the folder of each
// one already downloaded (in the dev folder, or the last opened game).
// Folders that are not studio games are left out.
func (a *App) Projects() (Library, error) {
	cfg := a.snapshot()
	lib := Library{Joined: joined(cfg), Games: []Project{}, Archived: []Project{}}
	if u, err := url.Parse(cfg.ForgeURL); err == nil {
		lib.Server = u.Host
	}

	seen := map[string]bool{}
	byRepo := map[string]int{} // owner/repo -> index in lib.Games
	add := func(dir string) {
		key := strings.ToLower(filepath.Clean(dir))
		if seen[key] {
			return
		}
		r := game.RemoteURL(dir)
		if r == "" || !game.SameHost(r, cfg.ForgeURL) {
			return // not a studio game
		}
		seen[key] = true
		if k := repoKey(r); k != "" {
			byRepo[k] = len(lib.Games)
		}
		lib.Games = append(lib.Games, Project{Name: projectName(dir), Dir: dir, CloneURL: r})
	}

	if !lib.Joined {
		return lib, nil
	}
	if cfg.DevDir != "" {
		entries, err := os.ReadDir(cfg.DevDir)
		if err != nil && !os.IsNotExist(err) {
			return lib, err
		}
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			dir := filepath.Join(cfg.DevDir, e.Name())
			if isProject(dir) {
				add(dir)
			}
		}
	}
	if cfg.GameDir != "" && isProject(cfg.GameDir) {
		add(cfg.GameDir)
	}

	repos, err := forge.New(cfg.ForgeURL, cfg.Token).ListOrgRepos(cfg.Org)
	if err != nil {
		lib.Problem = "Could not reach the studio server, so only the games already downloaded are shown."
	} else {
		// a downloaded game the server doesn't list under its name may
		// have been renamed: its copy follows the new name
		listed := map[string]bool{}
		for _, r := range repos {
			listed[repoKey(r.CloneURL)] = true
		}
		for i := range lib.Games {
			k := repoKey(lib.Games[i].CloneURL)
			if k == "" || listed[k] {
				continue
			}
			if u := a.followRename(lib.Games[i].Dir); u != "" {
				delete(byRepo, k)
				lib.Games[i].CloneURL = u
				byRepo[repoKey(u)] = i
			}
		}
	}
	archived := map[int]bool{} // downloaded games whose repository is archived
	for _, r := range repos {
		if i, ok := byRepo[repoKey(r.CloneURL)]; ok {
			lib.Games[i].Description = r.Description
			archived[i] = r.Archived
			continue
		}
		p := Project{
			Name:        tidyName(r.Name),
			CloneURL:    r.CloneURL,
			Description: r.Description,
		}
		if r.Archived {
			lib.Archived = append(lib.Archived, p)
		} else {
			lib.Games = append(lib.Games, p)
		}
	}
	if len(archived) > 0 {
		kept := lib.Games[:0:0]
		for i, p := range lib.Games {
			if archived[i] {
				lib.Archived = append(lib.Archived, p)
			} else {
				kept = append(kept, p)
			}
		}
		lib.Games = kept
	}

	for _, list := range [][]Project{lib.Games, lib.Archived} {
		sort.SliceStable(list, func(i, j int) bool {
			return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
		})
	}
	for i := range lib.Games {
		lib.Games[i].Update = projectHasUpdate(lib.Games[i].Dir)
	}
	return lib, nil
}

// projectHasUpdate refreshes the game's upstream refs and checks whether its
// downloaded branch is behind. Errors leave the picker quiet; the open-game
// status gives a more detailed offline message when needed.
func projectHasUpdate(dir string) bool {
	if dir == "" || !game.IsRepo(dir) {
		return false
	}
	up := game.Upstream(dir)
	if up == "" || game.FetchQuiet(dir) != nil {
		return false
	}
	_, n, onMain := behind(dir, up)
	return n > 0 || onMain > 0
}

// behind counts what the folder lacks from the server as last fetched:
// changes to the branch it tracks, and, when it is on a branch other than
// main, changes to main not merged into that branch yet. A task branch
// that tracks its own copy on the server would otherwise look up to date
// while main moved on.
func behind(dir, up string) (branch string, n, onMain int) {
	branch = game.Branch(dir)
	if main := game.MainRef(dir); main != "" && branch != strings.TrimPrefix(main, "origin/") {
		onMain, _ = game.Behind(dir, main)
		if up == main {
			// a branch not on the server yet: main is all there is to compare
			return branch, 0, onMain
		}
	}
	n, _ = game.Behind(dir, up)
	return branch, n, onMain
}

// joined reports whether this computer has an account on a server.
func joined(cfg *config.Config) bool {
	return cfg.ForgeURL != "" && cfg.Token != "" && cfg.Org != ""
}

// repoKey is "owner/repo" in lower case, for matching folders to the server.
func repoKey(u string) string {
	owner, repo, err := forge.SplitRepoURL(u)
	if err != nil {
		return ""
	}
	return strings.ToLower(owner + "/" + repo)
}

func isProject(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return true
	}
	_, err := os.Stat(filepath.Join(dir, "project.godot"))
	return err == nil
}

// projectName reads config/name from project.godot, else tidies the folder name.
func projectName(dir string) string {
	if v := godotSetting(dir, "config/name"); v != "" {
		return v
	}
	return tidyName(filepath.Base(dir))
}

// tidyName turns "space_race" into "Space Race".
func tidyName(base string) string {
	words := strings.FieldsFunc(base, func(r rune) bool { return r == '_' || r == '-' || r == ' ' })
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	if len(words) == 0 {
		return base
	}
	return strings.Join(words, " ")
}

// OpenProject makes dir the current game.
func (a *App) OpenProject(dir string) error {
	if !isProject(dir) {
		return fmt.Errorf("%s is not a game folder", dir)
	}
	// a studio game downloaded before the app set this, like pong
	if r := game.RemoteURL(dir); r != "" && game.SameHost(r, a.snapshot().ForgeURL) {
		if err := a.studioSettings(dir); err != nil {
			return err
		}
	}
	_, err := a.opened(dir, "")
	return err
}

// ResetData forgets everything this computer knows about the app, as if
// it had never been opened: name, folders, server, token and tasks, and
// the server login git keeps. It only touches this computer. Game folders
// and the downloaded Godot stay.
func (a *App) ResetData() error {
	cfg := a.snapshot()
	if cfg.ForgeURL != "" {
		if err := game.ForgetCredentials(cfg.ForgeURL, cfg.ForgeUser); err != nil {
			return fmt.Errorf("could not forget the server login: %v", err)
		}
	}

	dir, err := config.Dir()
	if err != nil {
		return err
	}
	// hold the lock so no other call saves the config back meanwhile
	a.mu.Lock()
	defer a.mu.Unlock()
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for _, e := range entries {
		if e.Name() == "godot" {
			continue // a big download, and not about who you are
		}
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return fmt.Errorf("could not delete %s: %v", e.Name(), err)
		}
	}
	a.cfg = &config.Config{}
	return nil
}

// StudioServer is the studio's development server, where invite codes are
// redeemed. build.go sets it from COLLAB_SERVER when that is set.
var StudioServer = "https://136-80-131-176.sslip.io"

// JoinServer redeems an invite: it makes this person an account on the
// studio server. Nothing else in the app works until they have one.
func (a *App) JoinServer(invite, name string) error {
	cfg := a.snapshot()
	name = strings.TrimSpace(name)
	if name == "" {
		name = cfg.Name
	}
	if name == "" {
		return fmt.Errorf("type your name")
	}
	invite = strings.TrimSpace(invite)
	if invite == "" {
		return fmt.Errorf("type your invite code")
	}
	// a bare code goes to the studio server; a full link names its own
	fallback := cfg.ServerURL
	if fallback == "" {
		fallback = StudioServer
	}
	server, code, err := join.ParseInvite(invite, fallback)
	if err != nil {
		return err
	}
	resp, err := join.Join(server, code, name)
	if err != nil {
		return fmt.Errorf("could not join: %v", err)
	}
	if err := game.ConfigureCredentials(resp.ForgeURL, resp.User, resp.Token); err != nil {
		return fmt.Errorf("could not store git credentials: %v", err)
	}
	org := resp.Org
	if org == "" && resp.RepoURL != "" {
		// an older server hands out one game: its owner is the org
		org, _, _ = forge.SplitRepoURL(resp.RepoURL)
	}
	return a.change(func(cfg *config.Config) {
		cfg.Name = name
		cfg.ServerURL = server
		cfg.ForgeURL = resp.ForgeURL
		cfg.Token = resp.Token
		cfg.ForgeUser = resp.User
		cfg.Invite = "" // redeemed
		cfg.Org = org
		game.SyncRepo(cfg)
	})
}

// Download gets a game from the server into the dev folder and opens it.
func (a *App) Download(cloneURL string) (Project, error) {
	cfg := a.snapshot()
	if cfg.DevDir == "" {
		return Project{}, fmt.Errorf("finish setup first")
	}
	_, repo, err := forge.SplitRepoURL(cloneURL)
	if err != nil {
		return Project{}, err
	}
	dir := filepath.Join(cfg.DevDir, repo)
	if !game.IsRepo(dir) {
		if err := needLFS(); err != nil {
			return Project{}, err
		}
		if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
			return Project{}, fmt.Errorf("%s already exists and is not this game", dir)
		}
		if err := game.GitRun(cfg.DevDir, "clone", cloneURL, dir); err != nil {
			return Project{}, fmt.Errorf("could not download the game: %v", err)
		}
	} else {
		// downloaded before: bring it up to date, as downloading promises
		catchUp(dir)
	}
	if err := a.studioSettings(dir); err != nil {
		return Project{}, err
	}
	return a.opened(dir, cloneURL)
}

// ---- the open project ----

// Status is the header of the project screen.
type Status struct {
	Game          string `json:"game"`
	Dir           string `json:"dir"`
	Me            string `json:"me"`      // the person's name
	BoardMe       string `json:"boardMe"` // who tasks are claimed as (forge login when on the forge)
	EngineMissing bool   `json:"engineMissing"`
}

// Status returns the open project's snapshot.
func (a *App) Status() Status {
	cfg := a.snapshot()
	st := Status{
		Dir: cfg.GameDir,
		Me:  personName(cfg),
	}
	if st.BoardMe = tasks.Me(cfg); st.BoardMe == "" {
		st.BoardMe = st.Me
	}
	if cfg.ForgeUser != "" {
		// tasks.Me may have asked the forge: remember it for this run
		a.mu.Lock()
		if c := a.loaded(); c.ForgeUser == "" {
			c.ForgeUser = cfg.ForgeUser
		}
		a.mu.Unlock()
	}
	if cfg.GameDir != "" {
		st.Game = projectName(cfg.GameDir)
	}
	if _, err := game.FindGodot(cfg); err != nil {
		st.EngineMissing = true
	}
	return st
}

// Sync is how the local copy compares with the server.
type Sync struct {
	State  string `json:"state"` // current, behind, offline, local, dirty
	Behind int    `json:"behind"`
	// on a branch other than main: the branch, and how many changes to
	// main it lacks (merging them in is the assistant's job, not Update's)
	Branch     string `json:"branch"`
	MainBehind int    `json:"mainBehind"`
	Dirty      bool   `json:"dirty"`
	Checked    int64  `json:"checked"` // unix ms
}

// CheckSync fetches quietly and reports whether updates are waiting.
func (a *App) CheckSync() Sync {
	dir := a.snapshot().GameDir
	s := Sync{Checked: time.Now().UnixMilli()}
	if !game.IsRepo(dir) {
		s.State = "local"
		return s
	}
	s.Dirty, _ = game.IsDirty(dir)
	up := game.Upstream(dir)
	if up == "" {
		s.State = "local"
		return s
	}
	if err := game.FetchQuiet(dir); err != nil {
		s.State = "offline"
	}
	branch, n, onMain := behind(dir, up)
	s.Behind, s.MainBehind = n, onMain
	if onMain > 0 {
		s.Branch = branch
	}
	if s.State == "" {
		s.State = "current"
		if n > 0 {
			s.State = "behind"
		}
	}
	return s
}

// Update pulls the latest version.
func (a *App) Update() (string, error) {
	return pullUpdates(a.snapshot().GameDir)
}

func pullUpdates(dir string) (string, error) {
	if !game.IsRepo(dir) {
		return "", fmt.Errorf("this is not a shared game folder")
	}
	if dirty, _ := game.IsDirty(dir); dirty {
		return "", fmt.Errorf("you have unsaved changes; ask your assistant to commit first")
	}
	if err := game.FetchQuiet(dir); err != nil {
		return "", fmt.Errorf("could not reach the server")
	}
	up := game.Tracking(dir)
	if up == "" {
		return "", fmt.Errorf("this branch is not on the server yet, so there is nothing to update it from")
	}
	n, err := game.Behind(dir, up)
	if err != nil {
		return "", err
	}
	if n == 0 {
		return "Already up to date.", nil
	}
	if _, err := game.GitOut(dir, "pull", "--ff-only", "--quiet"); err != nil {
		return "", fmt.Errorf("update failed: %v", err)
	}
	return fmt.Sprintf("Got %d update(s).", n), nil
}

// catchUp brings a game downloaded earlier up to date with the server, the
// way Update would, when that is safe: on main with nothing unsaved. On a
// task branch, offline, or with unsaved work it leaves the folder alone,
// and the game's header says what is waiting.
func catchUp(dir string) {
	main := game.MainRef(dir)
	if main == "" || game.Branch(dir) != strings.TrimPrefix(main, "origin/") {
		return
	}
	pullUpdates(dir)
}

// History is the "previous updates" list.
func (a *App) History() []game.Change {
	list, err := game.History(a.snapshot().GameDir, 30)
	if err != nil || list == nil {
		return []game.Change{}
	}
	return list
}

// Play runs the game in Godot, downloading Godot first if needed.
func (a *App) Play() (string, error) {
	cfg := a.snapshot()
	if cfg.GameDir == "" {
		return "", fmt.Errorf("open a project first")
	}
	godot, err := game.FindGodot(cfg)
	if err != nil {
		if godot, err = game.InstallGodot(cfg); err != nil {
			return "", fmt.Errorf("could not get the game engine: %v", err)
		}
		_ = a.change(func(cfg *config.Config) { cfg.GodotPath = godot })
	}
	if err := game.PlayDetached(godot, cfg.GameDir); err != nil {
		return "", err
	}
	if note := game.EngineNote(cfg.GameDir); note != "" {
		return "Game started. " + note, nil
	}
	return "Game started.", nil
}

// startTerminal opens the window BUILD runs the assistant in. The
// end-to-end tests replace it, since they can't open a real window.
var startTerminal = terminal.Open

// Build opens the assistant in the game folder, installing it first when it
// is missing. With a task id it opens it on that task; who is assigned is
// up to each person (Assign), so it changes nothing on the board.
func (a *App) Build(taskID string) (string, error) {
	cfg := a.snapshot()
	if cfg.GameDir == "" {
		return "", fmt.Errorf("open a project first")
	}
	t, err := game.HarnessTool(cfg)
	if err != nil {
		return "", err
	}

	var task *tasks.Task
	if taskID != "" {
		if task, err = tasks.GetWithComments(cfg, taskID); err != nil {
			return "", fmt.Errorf("could not read task #%s: %v", taskID, err)
		}
	}
	if err := a.change(func(cfg *config.Config) { cfg.TaskID = taskID }); err != nil {
		return "", err
	}

	line := t.Command
	msg := "Opening " + t.Name + "..."
	if !game.Installed(t.Command) {
		install, err := game.InstallLine(t)
		if err != nil {
			return "", err
		}
		line = install + " && " + t.Command
		msg = "Installing " + t.Name + ", then opening it..."
	}

	if err := tasks.WriteBrief(cfg.GameDir, task); err != nil {
		return "", fmt.Errorf("could not write the task brief: %v", err)
	}
	// the house rules come with collab: an older game gets this version's
	// here, and the assistant commits them on its branch, so SUBMIT passes
	// them on to the whole team. Not worth refusing to open over.
	if _, err := templates.Refresh(cfg.GameDir); err != nil {
		log.Printf("build: refresh the assistant rules: %v", err)
	}

	env := append(os.Environ(), "PATH="+game.PathWithExtras())
	env = append(env, game.HarnessEnv(cfg, personName(cfg), taskID)...)
	if err := startTerminal(cfg.GameDir, line, env, cfg.Terminal); err != nil {
		return "", err
	}
	return msg, nil
}

// Tasks lists everything on the board.
func (a *App) Tasks() []tasks.Task {
	list, err := tasks.Load(a.snapshot())
	if err != nil || list == nil {
		return []tasks.Task{}
	}
	return list
}

// AddTask puts a bug or feature on the board. kind is "bug" or "feature"
// and becomes the title's "Bug:" / "Feature:" prefix, which the board sorts
// by; details say what is wrong or wanted, for the team and the assistant
// that picks the task up.
func (a *App) AddTask(kind, title, details string) error {
	prefix, ok := map[string]string{"bug": "Bug: ", "feature": "Feature: "}[strings.ToLower(strings.TrimSpace(kind))]
	if !ok {
		return fmt.Errorf("pick Bug or Feature")
	}
	title = strings.Join(strings.Fields(title), " ")
	if title == "" {
		return fmt.Errorf("give it a short title")
	}
	details = strings.TrimSpace(details)
	if details == "" {
		if prefix == "Bug: " {
			return fmt.Errorf("describe the bug: what happens, and what should happen instead")
		}
		return fmt.Errorf("describe the feature: what it should do, and why")
	}
	cfg := a.snapshot()
	_, err := tasks.Create(cfg, prefix+title, details, personName(cfg))
	return err
}

// Assign puts you on a task, or (on false) takes you off it. Anyone can
// add or remove themselves, and several people can share a task.
func (a *App) Assign(taskID string, on bool) error {
	return tasks.Assign(a.snapshot(), taskID, on)
}

// Comment adds a message to a task's discussion.
func (a *App) Comment(taskID, text string) error {
	return tasks.AddComment(a.snapshot(), taskID, text)
}
