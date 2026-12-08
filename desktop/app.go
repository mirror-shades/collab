package main

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"

	"collab/internal/config"
	"collab/internal/game"
	"collab/internal/tasks"
)

// App is the window's backend, bound to the frontend as window.go.main.App.
type App struct {
	ctx context.Context
	cfg *config.Config
}

// Status is the home screen snapshot.
type Status struct {
	Game          string `json:"game"`
	Branch        string `json:"branch"`
	Head          string `json:"head"`
	Assistant     string `json:"assistant"`
	EngineMissing bool   `json:"engineMissing"`
	TasksOpen     int    `json:"tasksOpen"`
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	if cfg, err := config.Load(); err == nil {
		a.cfg = cfg
	}
}

// Status returns the current setup.
func (a *App) Status() Status {
	cfg := a.config()
	st := Status{Game: cfg.GameDir, Assistant: cfg.Harness}
	if game.IsRepo(cfg.GameDir) {
		st.Branch = game.Branch(cfg.GameDir)
		st.Head = game.Head(cfg.GameDir)
	}
	if _, err := game.FindGodot(cfg); err != nil {
		st.EngineMissing = true
	}
	if list, err := tasks.Load(cfg); err == nil {
		for _, t := range list {
			if !tasks.Done(t) {
				st.TasksOpen++
			}
		}
	}
	return st
}

// Play starts the game.
func (a *App) Play() (string, error) {
	cfg := a.config()
	if cfg.GameDir == "" {
		return "", fmt.Errorf("set up the game first")
	}
	godot, err := game.FindGodot(cfg)
	if err != nil {
		return "", fmt.Errorf("game engine not found; run the CLI setup once")
	}
	if err := game.PlayDetached(godot, cfg.GameDir); err != nil {
		return "", err
	}
	return "Game started.", nil
}

// Update pulls the latest version.
func (a *App) Update() (string, error) {
	cfg := a.config()
	if !game.IsRepo(cfg.GameDir) {
		return "", fmt.Errorf("this is not a game folder yet")
	}
	if dirty, _ := game.IsDirty(cfg.GameDir); dirty {
		return "", fmt.Errorf("you have unsaved changes; ask your assistant to commit first")
	}
	if err := game.Fetch(cfg.GameDir); err != nil {
		return "", fmt.Errorf("could not reach the server")
	}
	up := game.Upstream(cfg.GameDir)
	if up == "" {
		return "", fmt.Errorf("no upstream branch")
	}
	n, err := game.Behind(cfg.GameDir, up)
	if err != nil {
		return "", err
	}
	if n == 0 {
		return "Already up to date.", nil
	}
	if err := game.Pull(cfg.GameDir); err != nil {
		return "", fmt.Errorf("update failed: %v", err)
	}
	return fmt.Sprintf("Updated (%d change(s)).", n), nil
}

// Tasks lists everything on the board.
func (a *App) Tasks() []tasks.Task {
	list, err := tasks.Load(a.config())
	if err != nil {
		return []tasks.Task{}
	}
	return list
}

// AddTask puts a new idea on the board.
func (a *App) AddTask(title string) error {
	if title == "" {
		return fmt.Errorf("describe the idea first")
	}
	_, err := tasks.Create(a.config(), title, a.config().Name)
	return err
}

// StartTask claims a task and opens the assistant in a terminal.
func (a *App) StartTask(id string) (string, error) {
	cfg := a.config()
	if err := tasks.Claim(cfg, id, cfg.Name); err != nil {
		return "", err
	}
	harness, err := game.HarnessCommand(cfg)
	if err != nil {
		return "", err
	}
	if err := openTerminal(cfg.GameDir, harness); err != nil {
		return "", err
	}
	cfg.TaskID = id
	if err := cfg.Save(); err != nil {
		return "", err
	}
	return "Opening your assistant...", nil
}

func (a *App) config() *config.Config {
	if a.cfg == nil {
		if cfg, err := config.Load(); err == nil {
			a.cfg = cfg
		}
	}
	if a.cfg == nil {
		a.cfg = &config.Config{}
	}
	return a.cfg
}

// openTerminal starts an interactive terminal in dir running command.
func openTerminal(dir, command string) error {
	if runtime.GOOS != "windows" {
		return fmt.Errorf("opening a terminal is only supported on Windows for now")
	}
	cmd := exec.Command("cmd", "/c", "start", "", "cmd", "/k", command)
	cmd.Dir = dir
	return cmd.Run()
}
