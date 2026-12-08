package game

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"collab/internal/config"
)

// DefaultHarnessCmd maps a friendly assistant name to its command.
func DefaultHarnessCmd(name string) string {
	switch name {
	case "opencode":
		return "opencode"
	case "gpt":
		return "codex"
	case "claude":
		return "claude"
	}
	return name
}

// HarnessCommand returns the command that starts the chosen assistant.
func HarnessCommand(cfg *config.Config) (string, error) {
	if cfg.HarnessCmd != "" {
		return cfg.HarnessCmd, nil
	}
	if cfg.Harness == "" {
		return "", fmt.Errorf("no AI assistant selected; run `collab setup`")
	}
	return DefaultHarnessCmd(cfg.Harness), nil
}

// RunHarness starts the assistant inside the game folder.
func RunHarness(cfg *config.Config, taskID string) error {
	name, err := HarnessCommand(cfg)
	if err != nil {
		return err
	}

	cmd := commandFor(name)
	cmd.Dir = cfg.GameDir
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(),
		"COLLAB_TASK="+taskID,
		"COLLAB_USER="+cfg.Name,
		"COLLAB_TASKS_API="+cfg.TasksAPI,
	)
	return cmd.Run()
}

// commandFor handles Windows shims such as opencode.cmd.
func commandFor(name string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		if p, err := exec.LookPath(name); err == nil {
			switch strings.ToLower(filepath.Ext(p)) {
			case ".cmd", ".bat":
				return exec.Command("cmd.exe", "/c", p)
			}
			return exec.Command(p)
		}
	}
	return exec.Command(name)
}
