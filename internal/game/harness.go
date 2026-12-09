package game

import (
	"fmt"
	"os"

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

// HarnessEnv is what AGENTS.md promises the assistant: the person's name,
// the task id, where Godot is (it is usually not on PATH), and this app
// (for `collab task show|comment`).
func HarnessEnv(cfg *config.Config, user, taskID string) []string {
	godot, _ := FindGodot(cfg)
	self, _ := os.Executable() // `collab task ...` for the task discussion
	return []string{
		"COLLAB_TASK=" + taskID,
		"COLLAB_USER=" + user,
		"COLLAB_GODOT=" + godot,
		"COLLAB_APP=" + self,
	}
}
