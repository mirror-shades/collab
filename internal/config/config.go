// Package config stores the few settings the launcher needs.
package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// Config is everything the app remembers between runs.
type Config struct {
	Name       string `json:"name"`
	DevDir     string `json:"dev_dir,omitempty"`
	GameDir    string `json:"game_dir"`
	GodotPath  string `json:"godot_path"`
	Harness    string `json:"harness"`
	ForgeUser  string `json:"forge_user,omitempty"`
	ServerURL  string `json:"server_url,omitempty"`
	ForgeURL   string `json:"forge_url,omitempty"`
	Org        string `json:"org,omitempty"`      // forge organization with every game
	RepoURL    string `json:"repo_url,omitempty"` // the open game's repo, from its origin remote
	Token      string `json:"token,omitempty"`
	Invite     string `json:"invite,omitempty"` // a code entered but not yet redeemed
	TaskID     string `json:"current_task"`
}

// Dir is where config and local task data live.
// COLLAB_CONFIG_DIR overrides it (useful for tests).
func Dir() (string, error) {
	if d := os.Getenv("COLLAB_CONFIG_DIR"); d != "" {
		return d, nil
	}
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "collab"), nil
}

// Sub returns a path inside the config directory.
func Sub(name string) (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, name), nil
}

// Path is the config file location.
func Path() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "config.json"), nil
}

// Load reads the config, returning an empty config if none exists yet.
func Load() (*Config, error) {
	p, err := Path()
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return &Config{}, nil
	}
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

// Save writes the config to disk.
func (c *Config) Save() error {
	p, err := Path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o644)
}
