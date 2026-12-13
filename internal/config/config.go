// Package config stores the few settings the launcher needs.
package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

// Config is everything the app remembers between runs.
type Config struct {
	Name      string `json:"name"`
	DevDir    string `json:"dev_dir,omitempty"`
	GameDir   string `json:"game_dir"`
	GodotPath string `json:"godot_path"`
	Harness   string `json:"harness"`
	Terminal  string `json:"terminal,omitempty"` // where BUILD opens the assistant, if not the system one
	ForgeUser string `json:"forge_user,omitempty"`
	ServerURL string `json:"server_url,omitempty"`
	ForgeURL  string `json:"forge_url,omitempty"`
	Org       string `json:"org,omitempty"`      // forge organization with every game
	RepoURL   string `json:"repo_url,omitempty"` // the open game's repo, from its origin remote
	Token     string `json:"token,omitempty"`
	Invite    string `json:"invite,omitempty"` // a code entered but not yet redeemed
	TaskID    string `json:"current_task"`
}

// Dir is where the config and the downloaded Godot live.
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

// Save writes the config to disk. It holds the forge login token, so the
// file is readable by its owner only (0600, in a 0700 directory), and it is
// replaced atomically: a crash mid-save leaves the old file, not half a new
// one.
func (c *Config) Save() error {
	p, err := Path()
	if err != nil {
		return err
	}
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(p, b)
}

// writeFileAtomic writes b to a temporary file beside p, owner-only, then
// renames it over p. The rename also replaces a file an older version wrote
// world-readable, so p ends up 0600 either way.
func writeFileAtomic(p string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(p), ".config-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			tmp.Close()
			os.Remove(name)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil && runtime.GOOS != "windows" {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, p); err != nil {
		return err
	}
	ok = true
	return nil
}
