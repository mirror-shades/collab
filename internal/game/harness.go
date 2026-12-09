package game

import (
	"fmt"
	"os"

	"collab/internal/config"
)

// HarnessTool is the configured assistant: one of Tools. An unknown one
// (nothing chosen yet, or the old "custom" choice) means setup again.
func HarnessTool(cfg *config.Config) (Tool, error) {
	if t, ok := ToolByID(cfg.Harness); ok {
		return t, nil
	}
	return Tool{}, fmt.Errorf("choose your assistant in setup first")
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
