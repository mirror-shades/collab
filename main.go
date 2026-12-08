// Command collab is a tiny launcher for headless game development.
//
// It hides git, the engine and the repo behind four actions:
// Play, Update, Work on something, and setup.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"collab/internal/config"
	"collab/internal/forge"
	"collab/internal/game"
	"collab/internal/join"
	"collab/internal/tasks"
	"collab/internal/ui"
	"collab/templates"
)

const version = "0.1.0"

func main() {
	ui.Init()
	args := os.Args[1:]
	if len(args) == 0 {
		runDefault()
		return
	}

	switch args[0] {
	case "setup":
		runSetup()
	case "join":
		runJoin(loadConfig(), args[1:])
	case "init":
		withConfig(runInit)
	case "submit":
		withConfig(runSubmit)
	case "update":
		withConfig(runUpdate)
	case "play":
		withConfig(runPlay)
	case "tasks":
		withConfig(func(cfg *config.Config) { runTasks(cfg, args[1:]) })
	case "dev":
		withConfig(runDev)
	case "status":
		withConfig(runStatus)
	case "menu":
		withConfig(runMenu)
	case "help", "-h", "--help":
		usage()
	case "version", "-v", "--version":
		fmt.Println("collab", version)
	default:
		ui.Error("unknown command %q", args[0])
		usage()
		os.Exit(1)
	}
}

func usage() {
	fmt.Print(`collab - a tiny launcher for headless game development

Usage:
  collab                    open the menu (setup runs the first time)
  collab join <code|link>   join a game with an invite
  collab init               copy the project templates into the game folder
  collab setup              configure name, folder, assistant
  collab update             pull the latest game
  collab play               run the game
  collab tasks              list tasks   (--new "idea" adds one)
  collab dev                claim a task and open your AI assistant
  collab submit             upload the current change, open and merge a PR
  collab status             show the current setup
  collab help               this message
`)
}

func withConfig(fn func(*config.Config)) {
	cfg := mustConfig()
	game.SyncRepo(cfg) // the task board and submit follow the open game
	fn(cfg)
}

// loadConfig reads the config without forcing setup; commands that can
// prompt for what they need (such as join) use it.
func loadConfig() *config.Config {
	cfg, err := config.Load()
	if err != nil {
		ui.Error("could not read config: %v", err)
		os.Exit(1)
	}
	return cfg
}

func mustConfig() *config.Config {
	cfg, err := config.Load()
	if err != nil {
		ui.Error("could not read config: %v", err)
		os.Exit(1)
	}
	if cfg.GameDir == "" {
		ui.Warn("Nothing is set up yet.")
		runSetup()
		cfg, err = config.Load()
		if err != nil || cfg.GameDir == "" {
			os.Exit(1)
		}
	}
	return cfg
}

func runDefault() {
	cfg, err := config.Load()
	if err != nil || cfg.GameDir == "" {
		runSetup()
		cfg, err = config.Load()
		if err != nil || cfg.GameDir == "" {
			return
		}
	}
	runMenu(cfg)
}

func runSetup() {
	cfg, err := config.Load()
	if err != nil {
		ui.Error("could not read config: %v", err)
		cfg = &config.Config{}
	}

	ui.Title("Setup")
	ui.Dim("Press Enter to keep the value in brackets.")

	cfg.Name = ui.Prompt("Your name", cfg.Name)
	cfg.Invite = ui.Prompt("Invite code (optional)", cfg.Invite)

	defDir := cfg.GameDir
	if defDir == "" {
		home, _ := os.UserHomeDir()
		defDir = filepath.Join(home, "Documents", "MyGame")
	}
	cfg.GameDir = ui.Prompt("Game folder", defDir)
	if err := os.MkdirAll(cfg.GameDir, 0o755); err != nil {
		ui.Error("could not create %s: %v", cfg.GameDir, err)
	}

	options := []string{"OpenCode", "ChatGPT (codex)", "Claude"}
	def := 0
	switch cfg.Harness {
	case "gpt":
		def = 1
	case "claude":
		def = 2
	}
	chooseHarness(cfg, options, def)

	if p, err := game.FindGodot(cfg); err == nil {
		ui.Success("Found game engine: %s", p)
		cfg.GodotPath = p
	} else if ui.Confirm("Game engine not found. Download it now?", true) {
		ui.Info("Downloading Godot...")
		if p, err := game.InstallGodot(cfg); err != nil {
			ui.Error("download failed: %v", err)
		} else {
			cfg.GodotPath = p
			ui.Success("Installed: %s", p)
		}
	}

	cfg.ForgeURL = ui.Prompt("Forge URL (optional)", cfg.ForgeURL)

	if err := cfg.Save(); err != nil {
		ui.Error("could not save config: %v", err)
		return
	}
	p, _ := config.Path()
	ui.Success("Saved to %s", p)
}

func runJoin(cfg *config.Config, args []string) {
	if len(args) == 0 {
		ui.Error(`usage: collab join <invite-code-or-link>`)
		return
	}

	server, code, err := join.ParseInvite(args[0], cfg.ServerURL)
	if err != nil {
		server = ui.Prompt("Server URL", cfg.ServerURL)
		server, code, err = join.ParseInvite(args[0], server)
	}
	if err != nil {
		ui.Error("%v", err)
		return
	}

	if cfg.Name == "" {
		cfg.Name = ui.Prompt("Your name", "")
	}
	if cfg.Name == "" {
		ui.Error("a name is required")
		return
	}

	ui.Info("Joining...")
	resp, err := join.Join(server, code, cfg.Name)
	if err != nil {
		ui.Error("could not join: %v", err)
		return
	}

	cfg.ServerURL = server
	cfg.ForgeURL = resp.ForgeURL
	cfg.Token = resp.Token
	cfg.ForgeUser = resp.User
	cfg.Org = resp.Org

	if err := game.ConfigureCredentials(resp.ForgeURL, resp.User, resp.Token); err != nil {
		ui.Warn("could not store git credentials: %v", err)
	}

	// pick a game to download: older servers name one, newer ones list all
	repoURL := resp.RepoURL
	if cfg.Org == "" && repoURL != "" {
		cfg.Org, _, _ = forge.SplitRepoURL(repoURL)
	}
	if resp.Org != "" {
		repos, err := forge.New(cfg.ForgeURL, cfg.Token).ListOrgRepos(cfg.Org)
		switch {
		case err != nil:
			ui.Warn("could not list the games: %v", err)
		case len(repos) == 0:
			ui.Info("There are no games on the server yet.")
		default:
			names := make([]string, len(repos))
			for i, r := range repos {
				names[i] = r.Name
			}
			repoURL = repos[ui.Choose("Which game", names, 0)].CloneURL
		}
	}

	if repoURL != "" {
		_, repo, _ := forge.SplitRepoURL(repoURL)
		base := cfg.DevDir
		if base == "" {
			home, _ := os.UserHomeDir()
			base = filepath.Join(home, "Documents")
		}
		dir := ui.Prompt("Game folder", filepath.Join(base, repo))
		switch {
		case game.IsRepo(dir):
			ui.Info("The game is already here.")
			cfg.GameDir = dir
		case isDirEmpty(dir):
			ui.Info("Getting the game...")
			if err := game.Clone(repoURL, dir); err != nil {
				ui.Error("could not get the game: %v", err)
				return
			}
			cfg.GameDir = dir
		default:
			ui.Warn("%s is not empty and is not a game folder; skipping download.", dir)
		}
	}

	if cfg.Harness == "" {
		chooseHarness(cfg, []string{"OpenCode", "ChatGPT (codex)", "Claude"}, 0)
	}

	if err := cfg.Save(); err != nil {
		ui.Warn("could not save config: %v", err)
	}
	ui.Success("You're in, %s. Run `collab` to start.", cfg.Name)
}

func chooseHarness(cfg *config.Config, options []string, def int) {
	names := []string{"opencode", "gpt", "claude"}
	cfg.Harness = names[ui.Choose("AI assistant", options, def)]
	cfg.HarnessCmd = game.DefaultHarnessCmd(cfg.Harness)
}

func isDirEmpty(dir string) bool {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return true
	}
	return err == nil && len(entries) == 0
}

func runInit(cfg *config.Config) {
	if cfg.GameDir == "" {
		ui.Error("run `collab setup` or `collab join` first.")
		return
	}
	if err := os.MkdirAll(cfg.GameDir, 0o755); err != nil {
		ui.Error("could not create %s: %v", cfg.GameDir, err)
		return
	}

	wrote, err := templates.Copy(cfg.GameDir)
	for _, name := range templates.Files {
		if contains(wrote, name) {
			ui.Success("wrote %s", name)
		} else if err == nil {
			ui.Dim("kept existing %s", name)
		}
	}
	if err != nil {
		ui.Error("%v", err)
	}

	if !game.IsRepo(cfg.GameDir) {
		ui.Info("Starting version control...")
		if err := game.Git(cfg.GameDir, "init", "-b", "main"); err != nil {
			ui.Error("could not start version control: %v", err)
			return
		}
	}

	ui.Success("Project ready in %s", cfg.GameDir)
	ui.Dim("Next: add a task with `collab tasks --new \"...\"`, then run `collab dev`.")
}

func runSubmit(cfg *config.Config) {
	if !game.IsRepo(cfg.GameDir) {
		ui.Error("%s is not a git repository.", cfg.GameDir)
		return
	}
	if cfg.ForgeURL == "" || cfg.RepoURL == "" || cfg.Token == "" {
		ui.Error("this machine has not joined a game yet; run `collab join`.")
		return
	}

	branch := game.Branch(cfg.GameDir)
	if branch == "" || branch == "main" || branch == "master" {
		ui.Error("there is nothing to submit from %q; work happens on a feature branch.", orDash(branch))
		return
	}
	if dirty, _ := game.IsDirty(cfg.GameDir); dirty {
		ui.Error("there are unsaved changes; ask the assistant to commit them first.")
		return
	}

	owner, repo, err := forge.SplitRepoURL(cfg.RepoURL)
	if err != nil {
		ui.Error("%v", err)
		return
	}
	client := forge.New(cfg.ForgeURL, cfg.Token)

	ui.Info("Uploading %s...", branch)
	if err := game.Git(cfg.GameDir, "push", "-u", "origin", branch); err != nil {
		ui.Error("could not upload the change.")
		return
	}

	title := ui.Prompt("Title", branch)
	body := ui.Prompt("What changed", "")
	pr, err := client.CreatePR(owner, repo, title, branch, "main", body)
	if err != nil {
		ui.Error("could not open the review: %v", err)
		return
	}
	ui.Success("Opened #%d: %s", pr.Index, pr.URL)

	if err := client.MergePR(owner, repo, pr.Index); err != nil {
		ui.Warn("could not merge automatically: %v", err)
		ui.Info("The change is waiting for review at %s", pr.URL)
		return
	}
	ui.Success("Merged into main.")

	if err := game.Git(cfg.GameDir, "checkout", "main"); err == nil {
		if err := game.Pull(cfg.GameDir); err != nil {
			ui.Warn("merged, but the local copy could not update: %v", err)
		}
	}

	if cfg.TaskID != "" {
		if err := tasks.Complete(cfg, cfg.TaskID, title); err != nil {
			ui.Warn("could not update the task (kept %s): %v", cfg.TaskID, err)
		} else {
			ui.Success("Task %s marked done.", cfg.TaskID)
			cfg.TaskID = ""
			if err := cfg.Save(); err != nil {
				ui.Warn("could not save config: %v", err)
			}
		}
	}
}

func runMenu(cfg *config.Config) {
	for {
		fmt.Println()
		ui.Title(filepath.Base(cfg.GameDir))
		fmt.Println("  1) Play")
		fmt.Println("  2) Update")
		fmt.Println("  3) Work on something")
		fmt.Println("  4) Quit")
		switch ui.Prompt("Choose", "1") {
		case "1":
			runPlay(cfg)
		case "2":
			runUpdate(cfg)
		case "3":
			runDev(cfg)
		case "4", "q", "quit":
			return
		default:
			ui.Warn("Pick 1-4.")
		}
	}
}

func runPlay(cfg *config.Config) {
	if _, err := os.Stat(cfg.GameDir); err != nil {
		ui.Error("game folder not found: %s", cfg.GameDir)
		return
	}

	godot, err := game.FindGodot(cfg)
	if err != nil {
		if !ui.Confirm("Game engine not found. Download it now?", true) {
			return
		}
		ui.Info("Downloading Godot...")
		godot, err = game.InstallGodot(cfg)
		if err != nil {
			ui.Error("download failed: %v", err)
			return
		}
		if err := cfg.Save(); err != nil {
			ui.Warn("could not save config: %v", err)
		}
	}

	ui.Info("Starting the game...")
	if err := game.Play(godot, cfg.GameDir); err != nil {
		ui.Error("game exited with an error: %v", err)
	}
}

func runUpdate(cfg *config.Config) {
	if !game.IsRepo(cfg.GameDir) {
		ui.Error("%s is not a git repository yet.", cfg.GameDir)
		ui.Dim("Clone the game there first, or ask your admin for the setup link.")
		return
	}

	ui.Info("Fetching...")
	if err := game.Fetch(cfg.GameDir); err != nil {
		ui.Error("could not reach the server.")
		return
	}

	up := game.Upstream(cfg.GameDir)
	if up == "" {
		ui.Warn("this repository has no upstream branch.")
		return
	}
	n, err := game.Behind(cfg.GameDir, up)
	if err != nil {
		ui.Error("could not compare versions: %v", err)
		return
	}
	if n == 0 {
		ui.Success("Already up to date.")
		return
	}
	ui.Info("%d new change(s) available.", n)

	if dirty, _ := game.IsDirty(cfg.GameDir); dirty {
		if !ui.Confirm("You have unsaved changes. Keep them and update?", true) {
			return
		}
		if err := game.Stash(cfg.GameDir); err != nil {
			ui.Error("could not save your changes.")
			return
		}
		defer func() {
			if err := game.StashPop(cfg.GameDir); err != nil {
				ui.Warn("your changes are still in the stash: git stash pop")
			}
		}()
	}

	if err := game.Pull(cfg.GameDir); err != nil {
		ui.Error("update failed. See the message above.")
		return
	}
	ui.Success("Updated to the latest version.")
}

func runTasks(cfg *config.Config, args []string) {
	fs := flag.NewFlagSet("tasks", flag.ContinueOnError)
	newTitle := fs.String("new", "", "add a task")
	if err := fs.Parse(args); err != nil {
		return
	}

	if *newTitle != "" {
		t, err := tasks.Create(cfg, *newTitle, cfg.Name)
		if err != nil {
			ui.Error("could not add the task: %v", err)
			return
		}
		ui.Success("Added: %s", t.Title)
		return
	}

	list, err := tasks.Load(cfg)
	if err != nil {
		ui.Error("could not load tasks: %v", err)
		return
	}
	ui.Title("Tasks")
	renderTasks(list)
}

func runDev(cfg *config.Config) {
	list, err := tasks.Load(cfg)
	if err != nil {
		ui.Error("could not load tasks: %v", err)
		return
	}

	var open []tasks.Task
	for _, t := range list {
		if !tasks.Done(t) {
			open = append(open, t)
		}
	}
	if len(open) == 0 {
		ui.Info("Nothing to do yet. Add an idea with:")
		ui.Dim(`  collab tasks --new "your idea"`)
		return
	}

	ui.Title("Things to do")
	for i, t := range open {
		who := ""
		if t.ClaimedBy != "" {
			who = "  (" + t.ClaimedBy + ")"
		}
		fmt.Printf("  %d) %s%s\n", i+1, t.Title, who)
	}

	choice := ui.Prompt("Pick a task (q to cancel)", "1")
	if choice == "q" || choice == "quit" {
		return
	}
	n, err := strconv.Atoi(choice)
	if err != nil || n < 1 || n > len(open) {
		ui.Warn("That is not one of the options.")
		return
	}

	t := open[n-1]
	if t.ClaimedBy != "" && t.ClaimedBy != cfg.Name {
		ui.Warn("%s is already working on this one.", t.ClaimedBy)
		return
	}
	if err := tasks.Claim(cfg, t.ID, cfg.Name); err != nil {
		ui.Error("could not claim the task: %v", err)
		return
	}
	cfg.TaskID = t.ID
	if err := cfg.Save(); err != nil {
		ui.Warn("could not save config: %v", err)
	}

	ui.Success("Claimed: %s", t.Title)
	if !game.IsRepo(cfg.GameDir) {
		ui.Warn("the game folder is not a git repository yet; the assistant may not be able to submit.")
	}

	if err := tasks.WriteBrief(cfg.GameDir, &t); err != nil {
		ui.Warn("could not write the task brief: %v", err)
	}
	if err := game.RunHarness(cfg, t.ID); err != nil {
		ui.Error("assistant exited: %v", err)
		return
	}
	ui.Info("When you are done, ask your assistant to submit the change.")
}

func runStatus(cfg *config.Config) {
	ui.Title("Status")
	fmt.Printf("  User       %s\n", orDash(cfg.Name))
	fmt.Printf("  Game       %s\n", orDash(cfg.GameDir))
	if game.IsRepo(cfg.GameDir) {
		fmt.Printf("  Branch     %s (%s)\n", game.Branch(cfg.GameDir), game.Head(cfg.GameDir))
	} else {
		fmt.Println("  Branch     -")
	}
	fmt.Printf("  Assistant  %s\n", orDash(cfg.Harness))
	if p, err := game.FindGodot(cfg); err == nil {
		fmt.Printf("  Engine     %s\n", p)
	} else {
		fmt.Println("  Engine     not found")
	}
	if list, err := tasks.Load(cfg); err == nil {
		open := 0
		for _, t := range list {
			if !tasks.Done(t) {
				open++
			}
		}
		fmt.Printf("  Tasks      %d open\n", open)
	} else {
		fmt.Println("  Tasks      -")
	}
	if cfg.TaskID != "" {
		fmt.Printf("  Current    %s\n", cfg.TaskID)
	}
}

func renderTasks(list []tasks.Task) {
	if len(list) == 0 {
		ui.Dim(`No tasks yet. Add one with: collab tasks --new "your idea"`)
		return
	}
	for _, t := range list {
		mark := "[ ]"
		status := t.Status
		switch {
		case tasks.Done(t):
			mark, status = "[x]", "done"
		case t.ClaimedBy != "":
			mark, status = "[>]", t.ClaimedBy
		case status == "":
			status = "open"
		}
		fmt.Printf("  %s %-44s %s\n", mark, truncate(t.Title, 44), status)
	}
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-3]) + "..."
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
