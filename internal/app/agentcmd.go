package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"collab/internal/art"
	"collab/internal/forge"
	"collab/internal/game"
)

// The assistant can't press the window's buttons, so everything the window
// does has a command too. The collab skill (templates/game/.agents/skills/
// collab) documents them all for the assistant; keep the two in step. `collab task` is in assistant.go and
// `collab asset` in assetcmd.go; the rest is here:
//
//	collab help
//	collab status                      the open game: branch, updates, unsaved work, SUBMIT
//	collab play                        PLAY
//	collab update                      get the team's updates
//	collab history [N]                 the latest changes
//	collab submit ["title"] [-]        SUBMIT (description from stdin)
//	collab build [task]                BUILD: open another assistant window
//	collab blender ...                 local MCP for Blender (blendercmd.go)
//	collab game show | rename "Name" | describe "text"|- | archive
//	collab games list | download <game> | new "Name" 2d|3d ["description"]
//	collab games inspect <folder> | add <folder> [--name N] [--description D] [--leave F]...
//	collab games restore <game>
//	collab profile
//	collab setup show | check | name "Name" | assistant <id> | terminal <cmd>
//	collab setup folder <dir> | install git|lfs | shortcut | reset --yes
//	collab join <invite> ["name"] | join --check <invite>
//	collab app version | update
//
// Each takes --json to print what it read as JSON instead of text. Exit
// codes: 0 done, 1 failed, 3 SUBMIT sent the work but it waits for review.

// AgentCommands are the first arguments main hands to RunAgentCommand.
var AgentCommands = map[string]bool{
	"help": true, "status": true, "play": true, "update": true, "history": true,
	"submit": true, "build": true, "game": true, "games": true, "profile": true,
	"setup": true, "join": true, "app": true, "blender": true,
}

const agentUsage = `usage: collab <command> (the collab skill has them all)
  help
  status | play | update | history [N] | submit ["title"] [-] | build [task]
  task list [--all] | show [id] | add "title" [-] [--bug|--feature] | comment [id] "text"|-
  task assign [id] | unassign [id] | done [id]
  asset status | image | character | animate | tileset | edit | unzoom | sound | music | voice
  asset drafts | add <draft> <folder> [name] [--replace] | stop <draft> | discard <draft>
  asset library list [--kind K] [--search "words"] | show <id> | add <id> <folder> [name] [--replace]
  asset library publish <draft> [--name N] | remove <id>
  blender setup [--addons-dir DIR] | status | tools [name] | call <name> [JSON|-] | exec - | install-addon [--addons-dir DIR] | mcp
  blender skills [query] | skill <name|path>
  game show | rename "Name" | describe "text"|- | archive
  games list | download <game> | new "Name" 2d|3d ["description"] | inspect <folder>
  games add <folder> [--name "Name"] [--description "text"] [--leave folder]... | restore <game>
  profile
  setup show | check | name "Name" | assistant <id> | terminal <cmd> | folder <dir> | install git|lfs | shortcut | reset --yes
  join <invite> ["name"] | join --check <invite>
  app version | update
Add --json to print what a command reads as JSON. The blender mcp command uses stdio directly.`

// agentApp is the App for one command. It works on the game the command
// runs in (the assistant's), or else the one the window last opened, and
// leaves the window's open game alone.
func agentApp() *App {
	os.Setenv("PATH", game.PathWithExtras())
	a := &App{}
	forge.Refresh = a.refreshToken
	cfg := a.snapshot()
	dir := cfg.GameDir
	if wd, err := os.Getwd(); err == nil {
		if g, ok := art.FindGame(wd); ok {
			if r := game.RemoteURL(g); r != "" && game.SameHost(r, cfg.ForgeURL) {
				dir = g
			}
		}
	}
	a.mu.Lock()
	a.pinned, a.pinGame, a.cfg = true, dir, nil
	a.mu.Unlock()
	return a
}

// takeFlag removes every flag from args and says whether it was there.
func takeFlag(args []string, flag string) ([]string, bool) {
	var rest []string
	found := false
	for _, a := range args {
		if a == flag {
			found = true
			continue
		}
		rest = append(rest, a)
	}
	return rest, found
}

// takeValue removes every "--flag value" (or --flag=value) from args and
// returns the values.
func takeValue(args []string, flag string) ([]string, []string, error) {
	var rest, vals []string
	for i := 0; i < len(args); i++ {
		if v, ok := strings.CutPrefix(args[i], flag+"="); ok {
			vals = append(vals, v)
			continue
		}
		if args[i] == flag {
			if i+1 >= len(args) {
				return nil, nil, fmt.Errorf("%s needs a value", flag)
			}
			vals = append(vals, args[i+1])
			i++
			continue
		}
		rest = append(rest, args[i])
	}
	return rest, vals, nil
}

type agentCmd struct {
	a      *App
	args   []string
	json   bool
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
}

// errReview is SUBMIT sending the work without merging it.
type errReview struct{ msg string }

func (e errReview) Error() string { return e.msg }

func RunAgentCommand(name string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	args, asJSON := takeFlag(args, "--json")
	c := &agentCmd{args: args, json: asJSON, stdin: stdin, stdout: stdout, stderr: stderr}
	if name == "help" {
		fmt.Fprintln(stdout, agentUsage)
		return 0
	}
	if name == "blender" {
		// Blender needs local tools, but no game, git or studio account.
		os.Setenv("PATH", game.PathWithExtras())
	} else {
		c.a = agentApp()
		c.a.say = func(line string) { fmt.Fprintln(stdout, line) }
	}

	var err error
	switch name {
	case "status":
		err = c.status()
	case "play":
		if err = c.want(args, 0, 0, "play"); err == nil {
			err = c.msg(c.a.Play())
		}
	case "update":
		if err = c.want(args, 0, 0, "update"); err == nil {
			err = c.msg(c.a.Update())
		}
	case "history":
		err = c.history()
	case "submit":
		err = c.submit()
	case "build":
		err = c.build()
	case "blender":
		err = c.blender()
	case "game":
		err = c.gameCmd()
	case "games":
		err = c.games()
	case "profile":
		err = c.profile()
	case "setup":
		err = c.setup()
	case "join":
		err = c.join()
	case "app":
		err = c.app()
	default:
		err = fmt.Errorf("unknown command %q\n%s", name, agentUsage)
	}
	if r, ok := err.(errReview); ok {
		fmt.Fprintln(stdout, r.msg)
		return 3
	}
	if err != nil {
		fmt.Fprintf(stderr, "collab: %v\n", err)
		return 1
	}
	return 0
}

// out prints v as JSON with --json, else runs text.
func (c *agentCmd) out(v any, text func()) error {
	if c.json {
		enc := json.NewEncoder(c.stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(v)
	}
	text()
	return nil
}

func (c *agentCmd) msg(m string, err error) error {
	if err != nil {
		return err
	}
	fmt.Fprintln(c.stdout, m)
	return nil
}

// want checks the number of arguments after the subcommand.
func (c *agentCmd) want(args []string, min, max int, usage string) error {
	if len(args) < min || len(args) > max {
		return fmt.Errorf("usage: collab %s", usage)
	}
	return nil
}

// textArg is a text argument, or stdin for "-".
func (c *agentCmd) textArg(s string) (string, error) {
	if s != "-" {
		return strings.TrimSpace(s), nil
	}
	b, err := io.ReadAll(io.LimitReader(c.stdin, 1<<20))
	return strings.TrimSpace(string(b)), err
}

// ---- the open game ----

// AgentStatus is `collab status`.
type AgentStatus struct {
	Game        string `json:"game"`
	Folder      string `json:"folder"`
	Me          string `json:"me"`
	Login       string `json:"login"`
	Task        string `json:"task"` // COLLAB_TASK
	Branch      string `json:"branch"`
	Sync        string `json:"sync"` // current, behind, offline, local
	Behind      int    `json:"behind"`
	MainBehind  int    `json:"mainBehind"` // on a branch: changes to main not merged into it yet
	Unsaved     bool   `json:"unsaved"`    // uncommitted changes
	CanSubmit   bool   `json:"canSubmit"`
	SubmitNote  string `json:"submitNote"` // why not, or the suggested title
	EngineReady bool   `json:"engineReady"`
}

func (c *agentCmd) status() error {
	if err := c.want(c.args, 0, 0, "status"); err != nil {
		return err
	}
	st := c.a.Status()
	if st.Dir == "" {
		return fmt.Errorf("no game is open: run this in a game's folder, or open one with collab games download")
	}
	sy := c.a.CheckSync()
	sub := c.a.SubmitState()
	s := AgentStatus{
		Game: st.Game, Folder: st.Dir, Me: st.Me, Login: st.BoardMe,
		Task:   strings.TrimPrefix(strings.TrimSpace(os.Getenv("COLLAB_TASK")), "#"),
		Branch: game.Branch(st.Dir), Sync: sy.State, Behind: sy.Behind, MainBehind: sy.MainBehind, Unsaved: sy.Dirty,
		CanSubmit: sub.Can, SubmitNote: sub.Reason, EngineReady: !st.EngineMissing,
	}
	if sub.Can {
		s.SubmitNote = sub.Title
	}
	return c.out(s, func() {
		w := c.stdout
		fmt.Fprintf(w, "Game: %s (%s)\n", s.Game, s.Folder)
		fmt.Fprintf(w, "You: %s (%s)\n", s.Me, s.Login)
		if s.Task != "" {
			fmt.Fprintf(w, "Task: #%s\n", s.Task)
		}
		fmt.Fprintf(w, "Branch: %s\n", s.Branch)
		switch s.Sync {
		case "behind":
			fmt.Fprintf(w, "Updates: %d waiting from the team (collab update)\n", s.Behind)
		case "current":
			fmt.Fprintln(w, "Updates: up to date")
		case "offline":
			fmt.Fprintln(w, "Updates: could not reach the server")
		default:
			fmt.Fprintln(w, "Updates: this copy is not on the studio server")
		}
		if s.MainBehind > 0 {
			fmt.Fprintf(w, "Main: %d change(s) on main not in this branch yet (git fetch origin, then git merge origin/main)\n", s.MainBehind)
		}
		fmt.Fprintf(w, "Unsaved changes: %s\n", yesNo(s.Unsaved))
		if s.CanSubmit {
			fmt.Fprintf(w, "Submit: ready (%q)\n", s.SubmitNote)
		} else {
			fmt.Fprintf(w, "Submit: not ready: %s\n", s.SubmitNote)
		}
		if !s.EngineReady {
			fmt.Fprintln(w, "Engine: not installed yet (collab play installs it)")
		}
	})
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func (c *agentCmd) history() error {
	if err := c.want(c.args, 0, 1, "history [N]"); err != nil {
		return err
	}
	n := 30
	if len(c.args) == 1 {
		var err error
		if n, err = strconv.Atoi(c.args[0]); err != nil || n < 1 || n > 500 {
			return fmt.Errorf("N is how many changes to show, 1 to 500")
		}
	}
	dir := c.a.snapshot().GameDir
	if dir == "" {
		return fmt.Errorf("no game is open")
	}
	list, err := game.History(dir, n)
	if err != nil {
		return err
	}
	if list == nil {
		list = []game.Change{}
	}
	return c.out(list, func() {
		for _, ch := range list {
			when := ch.When
			if t, err := time.Parse(time.RFC3339, when); err == nil {
				when = t.Local().Format("2006-01-02 15:04")
			}
			fmt.Fprintf(c.stdout, "%s  %s  %s  %s\n", ch.Hash, when, ch.Author, ch.Subject)
		}
	})
}

func (c *agentCmd) submit() error {
	if err := c.want(c.args, 0, 2, `submit ["title"] [-]  (- reads the description from stdin)`); err != nil {
		return err
	}
	st := c.a.SubmitState()
	if !st.Can {
		return fmt.Errorf("%s", st.Reason)
	}
	title, body := st.Title, st.Body
	if len(c.args) >= 1 {
		title = strings.TrimSpace(c.args[0])
	}
	if len(c.args) == 2 {
		if c.args[1] != "-" {
			return fmt.Errorf(`usage: collab submit ["title"] [-]`)
		}
		var err error
		if body, err = c.textArg("-"); err != nil {
			return err
		}
	}
	msg, merged, err := c.a.submit(title, body)
	if err != nil {
		return err
	}
	if !merged {
		return errReview{msg}
	}
	fmt.Fprintln(c.stdout, msg)
	return nil
}

func (c *agentCmd) build() error {
	if err := c.want(c.args, 0, 1, "build [task]"); err != nil {
		return err
	}
	id := ""
	if len(c.args) == 1 {
		id = strings.TrimPrefix(c.args[0], "#")
	}
	return c.msg(c.a.Build(id))
}

// ---- the game's settings (the gear) ----

func (c *agentCmd) gameCmd() error {
	const usage = `game show | rename "Name" | describe "text"|- | archive`
	if len(c.args) == 0 {
		return fmt.Errorf("usage: collab %s", usage)
	}
	sub, args := c.args[0], c.args[1:]
	switch sub {
	case "show":
		if err := c.want(args, 0, 0, "game show"); err != nil {
			return err
		}
		s, err := c.a.GameSettings()
		if err != nil {
			return err
		}
		return c.out(s, func() {
			fmt.Fprintf(c.stdout, "Name: %s\nDescription: %s\nOn the server: %s\nThis copy: %s\n", s.Name, s.Description, s.Repo, s.Folder)
			if s.Offline {
				fmt.Fprintln(c.stdout, "(could not reach the server: this is what this copy says)")
			}
		})
	case "rename", "describe":
		if err := c.want(args, 1, 1, usage); err != nil {
			return err
		}
		s, err := c.a.GameSettings()
		if err != nil {
			return err
		}
		if s.Offline {
			return fmt.Errorf("could not reach the studio server")
		}
		v, err := c.textArg(args[0])
		if err != nil {
			return err
		}
		if sub == "rename" {
			return c.msg(c.a.SaveGameSettings(v, s.Description))
		}
		return c.msg(c.a.SaveGameSettings(s.Name, v))
	case "archive":
		if err := c.want(args, 0, 0, "game archive"); err != nil {
			return err
		}
		if err := c.a.ArchiveGame(); err != nil {
			return err
		}
		fmt.Fprintln(c.stdout, "Archived: it is off everyone's games list. collab games restore brings it back.")
		return nil
	}
	return fmt.Errorf("usage: collab %s", usage)
}

// ---- every game on the studio server (Projects) ----

func (c *agentCmd) games() error {
	const usage = `games list | download <game> | new "Name" 2d|3d ["description"] | inspect <folder> | add <folder> [--name "Name"] [--description "text"] [--leave folder]... | restore <game>`
	if len(c.args) == 0 {
		return fmt.Errorf("usage: collab %s", usage)
	}
	sub, args := c.args[0], c.args[1:]
	switch sub {
	case "list":
		if err := c.want(args, 0, 0, "games list"); err != nil {
			return err
		}
		lib, err := c.a.Projects()
		if err != nil {
			return err
		}
		return c.out(lib, func() {
			w := c.stdout
			if !lib.Joined {
				fmt.Fprintln(w, "This computer has not joined the studio yet (collab join).")
				return
			}
			if lib.Problem != "" {
				fmt.Fprintln(w, lib.Problem)
			}
			printGames := func(list []Project) {
				for _, p := range list {
					where := "not downloaded"
					if p.Dir != "" {
						where = p.Dir
					}
					fmt.Fprintf(w, "- %s [%s]: %s\n", p.Name, repoName(p.CloneURL), where)
					if p.Description != "" {
						fmt.Fprintf(w, "    %s\n", p.Description)
					}
				}
			}
			fmt.Fprintf(w, "Games on %s:\n", lib.Server)
			printGames(lib.Games)
			if len(lib.Archived) > 0 {
				fmt.Fprintln(w, "Archived:")
				printGames(lib.Archived)
			}
		})
	case "download":
		if err := c.want(args, 1, 1, "games download <game>"); err != nil {
			return err
		}
		p, err := c.findGame(args[0], false)
		if err != nil {
			return err
		}
		got, err := c.a.Download(p.CloneURL)
		if err != nil {
			return err
		}
		fmt.Fprintf(c.stdout, "%s is in %s\n", got.Name, got.Dir)
		return nil
	case "new":
		if err := c.want(args, 2, 3, `games new "Name" 2d|3d ["description"]`); err != nil {
			return err
		}
		desc := ""
		if len(args) == 3 {
			desc = args[2]
		}
		p, err := c.a.NewGame(args[0], desc, args[1])
		if err != nil {
			return err
		}
		fmt.Fprintf(c.stdout, "Started %s on the studio server; it is in %s\n", p.Name, p.Dir)
		return nil
	case "inspect":
		if err := c.want(args, 1, 1, "games inspect <folder>"); err != nil {
			return err
		}
		g, err := c.a.LookAtGame(args[0])
		if err != nil {
			return err
		}
		return c.out(g, func() {
			w := c.stdout
			fmt.Fprintf(w, "%s (%s)\n", g.Name, g.Dir)
			if g.Description != "" {
				fmt.Fprintf(w, "Description: %s\n", g.Description)
			}
			fmt.Fprintf(w, "Would upload %d files, %s\n", g.Files, size(g.Bytes))
			if len(g.Folders) > 0 {
				fmt.Fprintln(w, "Biggest folders (leave one out with --leave):")
				for _, f := range g.Folders {
					fmt.Fprintf(w, "- %s: %d files, %s\n", f.Path, f.Files, size(f.Bytes))
				}
			}
			if len(g.Left) > 0 {
				fmt.Fprintln(w, "Left behind (the game ignores them):")
				for _, f := range g.Left {
					fmt.Fprintf(w, "- %s: %s\n", f.Path, size(f.Bytes))
				}
			}
		})
	case "add":
		args, names, err := takeValue(args, "--name")
		if err != nil {
			return err
		}
		args, descs, err := takeValue(args, "--description")
		if err != nil {
			return err
		}
		args, leave, err := takeValue(args, "--leave")
		if err != nil {
			return err
		}
		if err := c.want(args, 1, 1, `games add <folder> [--name "Name"] [--description "text"] [--leave folder]...`); err != nil {
			return err
		}
		name, desc := last(names), last(descs)
		if len(descs) == 0 {
			if g, err := c.a.LookAtGame(args[0]); err == nil {
				desc = g.Description
			}
		}
		p, err := c.a.AddGame(args[0], name, desc, leave)
		if err != nil {
			return err
		}
		fmt.Fprintf(c.stdout, "Added %s to the studio; the studio's copy is in %s (the original folder is untouched)\n", p.Name, p.Dir)
		return nil
	case "restore":
		if err := c.want(args, 1, 1, "games restore <game>"); err != nil {
			return err
		}
		p, err := c.findGame(args[0], true)
		if err != nil {
			return err
		}
		if err := c.a.RestoreGame(p.CloneURL); err != nil {
			return err
		}
		fmt.Fprintf(c.stdout, "%s is back on everyone's games list.\n", p.Name)
		return nil
	}
	return fmt.Errorf("usage: collab %s", usage)
}

func last(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[len(s)-1]
}

// repoName is the repository's name from its clone URL.
func repoName(cloneURL string) string {
	if _, repo, err := forge.SplitRepoURL(cloneURL); err == nil {
		return repo
	}
	return cloneURL
}

// findGame finds a game on the server by its name, its repository's name
// or its clone URL, among the archived ones or the others.
func (c *agentCmd) findGame(q string, archived bool) (Project, error) {
	lib, err := c.a.Projects()
	if err != nil {
		return Project{}, err
	}
	list := lib.Games
	if archived {
		list = lib.Archived
	}
	q = strings.TrimSpace(q)
	for _, p := range list {
		if strings.EqualFold(p.Name, q) || strings.EqualFold(repoName(p.CloneURL), q) ||
			strings.EqualFold(p.CloneURL, q) || repoKey(p.CloneURL) != "" && repoKey(p.CloneURL) == repoKey(q) {
			return p, nil
		}
	}
	where := "on the games list"
	if archived {
		where = "among the archived games"
	}
	return Project{}, fmt.Errorf("no game called %q %s (collab games list shows them)", q, where)
}

func size(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(b)/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(b)/(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(b)/(1<<10))
	}
	return fmt.Sprintf("%d bytes", b)
}

// ---- the person ----

func (c *agentCmd) profile() error {
	if err := c.want(c.args, 0, 0, "profile"); err != nil {
		return err
	}
	p, err := c.a.Profile()
	if err != nil {
		return err
	}
	return c.out(p, func() {
		w := c.stdout
		fmt.Fprintf(w, "%s (%s)\n", p.Name, p.Login)
		if p.SubmissionsError != "" {
			fmt.Fprintln(w, p.SubmissionsError)
		} else {
			merged := 0
			for _, s := range p.Submissions {
				if s.Merged {
					merged++
				}
			}
			fmt.Fprintf(w, "Submissions in the last year: %d (%d merged)\n", len(p.Submissions), merged)
			for i, s := range p.Submissions {
				if i == 10 {
					fmt.Fprintf(w, "  ... and %d more (--json lists them all)\n", len(p.Submissions)-10)
					break
				}
				state := "waiting for review"
				if s.Merged {
					state = "merged"
				}
				fmt.Fprintf(w, "  %s  %s: %s (%s)\n", s.Time.Local().Format("2006-01-02"), s.Game, s.Title, state)
			}
		}
		if p.GenerationsError != "" {
			fmt.Fprintln(w, p.GenerationsError)
			return
		}
		var usd float64
		for _, g := range p.Generations {
			if g.USD != nil {
				usd += *g.USD
			}
		}
		fmt.Fprintf(w, "Art and sound made: %d, costing the studio $%.2f in all\n", len(p.Generations), usd)
	})
}

// AgentSetup is `collab setup show`.
type AgentSetup struct {
	Name       string   `json:"name"`
	Assistant  string   `json:"assistant"`
	Assistants []string `json:"assistants"`
	Terminal   string   `json:"terminal"`
	DevFolder  string   `json:"devFolder"`
	Server     string   `json:"server"`
	Joined     bool     `json:"joined"`
	Needs      Needs    `json:"needs"`
	Version    string   `json:"version"`
}

func (c *agentCmd) setup() error {
	const usage = `setup show | check | name "Name" | assistant <id> | terminal <cmd> | folder <dir> | install git|lfs | shortcut | reset --yes`
	if len(c.args) == 0 {
		return fmt.Errorf("usage: collab %s", usage)
	}
	sub, args := c.args[0], c.args[1:]
	cur := c.a.GetSetup()
	switch sub {
	case "show", "check":
		if err := c.want(args, 0, 0, "setup "+sub); err != nil {
			return err
		}
		s := AgentSetup{
			Name: cur.Name, Assistant: cur.Harness, Terminal: cur.Terminal, DevFolder: cur.DevDir,
			Server: cur.Server, Joined: cur.Joined, Needs: c.a.Requirements(), Version: Version,
		}
		for _, t := range cur.Tools {
			s.Assistants = append(s.Assistants, t.ID)
		}
		return c.out(s, func() {
			w := c.stdout
			if sub == "show" {
				fmt.Fprintf(w, "Name: %s\nAssistant: %s (choices: %s)\n", s.Name, s.Assistant, strings.Join(s.Assistants, ", "))
				if s.Terminal != "" {
					fmt.Fprintf(w, "Terminal: %s\n", s.Terminal)
				}
				fmt.Fprintf(w, "Dev folder: %s\n", s.DevFolder)
				if s.Joined {
					fmt.Fprintf(w, "Studio server: %s\n", s.Server)
				} else {
					fmt.Fprintln(w, "Studio server: not joined yet (collab join)")
				}
				fmt.Fprintf(w, "collab version: %s\n", s.Version)
			}
			switch {
			case s.Needs.Git:
				fmt.Fprintln(w, "Git: missing (collab setup install git)")
			case s.Needs.LFS:
				fmt.Fprintln(w, "Git: installed. Git LFS: missing (collab setup install lfs)")
			default:
				fmt.Fprintln(w, "Git and Git LFS: installed")
			}
		})
	case "name":
		if err := c.want(args, 1, 1, `setup name "Name"`); err != nil {
			return err
		}
		if err := c.a.SetName(args[0]); err != nil {
			return err
		}
		fmt.Fprintf(c.stdout, "Your name is now %s.\n", strings.TrimSpace(args[0]))
		return nil
	case "assistant":
		if err := c.want(args, 1, 1, "setup assistant <id>"); err != nil {
			return err
		}
		if err := c.a.SaveSetup(args[0], cur.DevDir, cur.Terminal); err != nil {
			var ids []string
			for _, t := range cur.Tools {
				ids = append(ids, t.ID)
			}
			return fmt.Errorf("%v (choices: %s)", err, strings.Join(ids, ", "))
		}
		fmt.Fprintf(c.stdout, "BUILD now opens %s.\n", args[0])
		return nil
	case "folder":
		if err := c.want(args, 1, 1, "setup folder <dir>"); err != nil {
			return err
		}
		dir, err := filepath.Abs(args[0])
		if err != nil {
			return err
		}
		if err := c.a.SaveSetup(cur.Harness, dir, cur.Terminal); err != nil {
			return err
		}
		fmt.Fprintf(c.stdout, "Games now go in %s.\n", dir)
		return nil
	case "terminal":
		if err := c.want(args, 1, 1, "setup terminal <cmd>"); err != nil {
			return err
		}
		if err := c.a.SaveSetup(cur.Harness, cur.DevDir, args[0]); err != nil {
			return err
		}
		if t := strings.TrimSpace(args[0]); t != "" {
			fmt.Fprintf(c.stdout, "BUILD opens in %s.\n", t)
		} else {
			fmt.Fprintln(c.stdout, "BUILD opens in the system terminal.")
		}
		return nil
	case "install":
		if err := c.want(args, 1, 1, "setup install git|lfs"); err != nil {
			return err
		}
		switch args[0] {
		case "git":
			return c.msg(c.a.InstallGit())
		case "lfs":
			return c.msg(c.a.InstallLFS())
		}
		return fmt.Errorf("usage: collab setup install git|lfs")
	case "shortcut":
		if err := c.want(args, 0, 0, "setup shortcut"); err != nil {
			return err
		}
		if c.a.HasShortcut() {
			fmt.Fprintln(c.stdout, "The desktop already has a collab shortcut.")
			return nil
		}
		if err := c.a.AddShortcut(); err != nil {
			return err
		}
		fmt.Fprintln(c.stdout, "Put a collab shortcut on the desktop.")
		return nil
	case "reset":
		if len(args) != 1 || args[0] != "--yes" {
			return fmt.Errorf("this forgets this computer's account, settings, tasks and saved git login (game folders and Godot stay); add --yes to do it")
		}
		if err := c.a.ResetData(); err != nil {
			return err
		}
		fmt.Fprintln(c.stdout, "Reset: collab asks for an invite again the next time it opens.")
		return nil
	}
	return fmt.Errorf("usage: collab %s", usage)
}

func (c *agentCmd) join() error {
	args, check := takeFlag(c.args, "--check")
	if check {
		if err := c.want(args, 1, 1, "join --check <invite>"); err != nil {
			return err
		}
		if err := c.a.CheckInvite(args[0]); err != nil {
			return err
		}
		fmt.Fprintln(c.stdout, "That invite would be accepted.")
		return nil
	}
	if err := c.want(args, 1, 2, `join <invite> ["name"]`); err != nil {
		return err
	}
	name := ""
	if len(args) == 2 {
		name = args[1]
	}
	if err := c.a.JoinServer(args[0], name); err != nil {
		return err
	}
	fmt.Fprintln(c.stdout, "Joined the studio.")
	return nil
}

func (c *agentCmd) app() error {
	if len(c.args) != 1 || c.args[0] != "version" && c.args[0] != "update" {
		return fmt.Errorf("usage: collab app version | update")
	}
	info, err := c.a.CheckForUpdate()
	if err != nil {
		return err
	}
	if c.args[0] == "version" {
		return c.out(info, func() {
			fmt.Fprintf(c.stdout, "collab %s\n", info.Current)
			if info.Available != "" {
				fmt.Fprintf(c.stdout, "%s is out (collab app update installs it): %s\n", info.Available, info.URL)
			} else {
				fmt.Fprintln(c.stdout, "This is the latest.")
			}
		})
	}
	if info.Available == "" {
		fmt.Fprintf(c.stdout, "collab %s is the latest.\n", info.Current)
		return nil
	}
	rel, err := installUpdate()
	if err != nil {
		return fmt.Errorf("could not install %s: %v (download it from %s)", info.Available, err, info.URL)
	}
	fmt.Fprintf(c.stdout, "Installed collab %s. Close collab and open it again to use it.\n", rel.Version)
	return nil
}

// ---- the Assets tab's drafts: `collab asset drafts|add|stop|discard` ----

var draftCommands = map[string]bool{"drafts": true, "add": true, "stop": true, "discard": true}

// AgentDraft is one entry of `collab asset drafts`.
type AgentDraft struct {
	ID          string   `json:"id"`
	Kind        string   `json:"kind"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Status      string   `json:"status"` // drawing, ready, failed, ingame
	Error       string   `json:"error,omitempty"`
	By          string   `json:"by,omitempty"`
	Started     string   `json:"started,omitempty"`
	Files       []string `json:"files"`   // ingame: inside the game; drafts: just the names
	AddedTo     []string `json:"addedTo"` // where it was added to the game
	EditOf      string   `json:"editOf,omitempty"`
}

func runDraftCommand(args []string, stdout, stderr io.Writer) int {
	args, asJSON := takeFlag(args, "--json")
	c := &agentCmd{a: agentApp(), args: args, json: asJSON, stdout: stdout, stderr: stderr}
	if err := c.draft(); err != nil {
		fmt.Fprintf(stderr, "collab: %v\n", err)
		return 1
	}
	return 0
}

func (c *agentCmd) draft() error {
	sub, args := c.args[0], c.args[1:]
	switch sub {
	case "drafts":
		if err := c.want(args, 0, 0, "asset drafts"); err != nil {
			return err
		}
		items, err := c.a.ArtList()
		if err != nil {
			return err
		}
		list := []AgentDraft{}
		for _, it := range items {
			d := AgentDraft{
				ID: it.ID, Kind: it.Kind, Name: it.Name, Description: it.Description, Status: it.Status,
				Error: it.Error, By: it.By, Files: []string{}, AddedTo: it.AddedTo, EditOf: it.EditOf,
			}
			if d.AddedTo == nil {
				d.AddedTo = []string{}
			}
			if !it.Started.IsZero() {
				d.Started = it.Started.Local().Format("2006-01-02 15:04")
			}
			for _, p := range it.Pics {
				if it.Status == "ingame" {
					d.Files = append(d.Files, p.Path)
				} else {
					d.Files = append(d.Files, p.Name)
				}
			}
			list = append(list, d)
		}
		return c.out(list, func() {
			w := c.stdout
			heading := false
			for _, d := range list {
				if d.Status == "ingame" {
					continue
				}
				if !heading {
					fmt.Fprintln(w, "Drafts in the Assets tab (newest first):")
					heading = true
				}
				fmt.Fprintf(w, "- %s  %s %s %q, %s", d.ID, d.Kind, d.Name, d.Description, d.Status)
				if d.Error != "" {
					fmt.Fprintf(w, " (%s)", d.Error)
				}
				if d.By != "" {
					fmt.Fprintf(w, ", by %s", d.By)
				}
				fmt.Fprintln(w)
				if len(d.AddedTo) > 0 {
					fmt.Fprintf(w, "    added to the game as %s\n", strings.Join(d.AddedTo, ", "))
				}
			}
			if !heading {
				fmt.Fprintln(w, "No drafts in the Assets tab.")
			}
			heading = false
			for _, d := range list {
				if d.Status != "ingame" {
					continue
				}
				if !heading {
					fmt.Fprintln(w, "Generated art and sound already in the game:")
					heading = true
				}
				fmt.Fprintf(w, "- %s %s %q: %s\n", d.Kind, d.Name, d.Description, strings.TrimPrefix(d.ID, "game:"))
			}
		})
	case "add":
		args, replace := takeFlag(args, "--replace")
		if err := c.want(args, 2, 3, "asset add <draft> <folder> [name] [--replace]"); err != nil {
			return err
		}
		item, err := c.draftItem(args[0])
		if err != nil {
			return err
		}
		name := item.Name
		if len(args) == 3 {
			name = args[2]
		}
		where, err := c.a.ArtAdd(item.ID, args[1], name, replace)
		if err != nil {
			return err
		}
		fmt.Fprintf(c.stdout, "Added to the game as %s\n", where)
		return nil
	case "stop":
		if err := c.want(args, 1, 1, "asset stop <draft>"); err != nil {
			return err
		}
		item, err := c.draftItem(args[0])
		if err != nil {
			return err
		}
		if item.Status != "drawing" {
			return fmt.Errorf("it isn't being made (it is %s)", item.Status)
		}
		if item.Job != "" {
			client, err := c.a.artClient()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := client.Cancel(ctx, item.Job); err != nil {
				return fmt.Errorf("could not stop it: %v", err)
			}
		}
		item.Status, item.Error = "failed", "Stopped."
		if err := writeArtItem(c.a.snapshot().GameDir, item); err != nil {
			return err
		}
		fmt.Fprintln(c.stdout, "Stopped.")
		return nil
	case "discard":
		if err := c.want(args, 1, 1, "asset discard <draft>"); err != nil {
			return err
		}
		item, err := c.draftItem(args[0])
		if err != nil {
			return err
		}
		if item.Status == "drawing" && item.Job != "" {
			if client, err := c.a.artClient(); err == nil {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				_ = client.Cancel(ctx, item.Job) // not worth keeping it over
				cancel()
			}
		}
		if err := c.a.ArtDiscard(item.ID); err != nil {
			return err
		}
		fmt.Fprintln(c.stdout, "Discarded. Copies already added to the game stay.")
		return nil
	}
	return fmt.Errorf("unknown asset command %q", sub)
}

// draftItem reads a draft of the open game's Assets tab.
func (c *agentCmd) draftItem(id string) (ArtItem, error) {
	g, err := c.a.artGame()
	if err != nil {
		return ArtItem{}, err
	}
	if strings.HasPrefix(id, "game:") {
		return ArtItem{}, fmt.Errorf("that is already in the game, not a draft")
	}
	item, err := readArtItem(g, id)
	if err != nil {
		return ArtItem{}, fmt.Errorf("no draft %q (collab asset drafts lists them)", id)
	}
	return item, nil
}
