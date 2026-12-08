package game

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"collab/internal/config"
)

// FindGodot returns the engine binary: the configured one, or one on PATH.
func FindGodot(cfg *config.Config) (string, error) {
	if cfg.GodotPath != "" {
		if _, err := os.Stat(cfg.GodotPath); err == nil {
			return cfg.GodotPath, nil
		}
	}
	for _, name := range []string{"godot", "godot4", "Godot"} {
		if p, err := exec.LookPath(name); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("godot not found")
}

// Play runs the game.
func Play(godot, dir string) error {
	cmd := exec.Command(godot, "--path", dir)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// PlayDetached starts the game without attaching the terminal (for the
// desktop window, which has no console).
func PlayDetached(godot, dir string) error {
	return Quiet(exec.Command(godot, "--path", dir)).Start()
}

type release struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

// InstallGodot downloads the latest stable engine into the config directory.
func InstallGodot(cfg *config.Config) (string, error) {
	if runtime.GOOS == "darwin" {
		return "", fmt.Errorf("automatic install is not supported on macOS yet; set godot_path manually")
	}

	rel, err := latestRelease()
	if err != nil {
		return "", err
	}
	assetName, assetURL, err := pickAsset(rel)
	if err != nil {
		return "", err
	}

	dir, err := config.Sub("godot")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}

	zipPath := filepath.Join(dir, assetName)
	if err := download(assetURL, zipPath); err != nil {
		return "", err
	}
	exe, err := unzipExecutable(zipPath, dir)
	if err != nil {
		return "", err
	}
	os.Remove(zipPath)
	if runtime.GOOS != "windows" {
		os.Chmod(exe, 0o755)
	}

	cfg.GodotPath = exe
	return exe, nil
}

func latestRelease() (*release, error) {
	req, err := http.NewRequest(http.MethodGet, "https://api.github.com/repos/godotengine/godot/releases/latest", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "collab-cli")
	req.Header.Set("Accept", "application/vnd.github+json")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("godot releases returned %s", resp.Status)
	}

	var rel release
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return nil, err
	}
	return &rel, nil
}

func pickAsset(rel *release) (string, string, error) {
	var want []string
	switch runtime.GOOS {
	case "windows":
		want = []string{"win64", ".exe.zip"}
	case "linux":
		want = []string{"linux.x86_64", ".zip"}
	default:
		return "", "", fmt.Errorf("no automatic install for %s", runtime.GOOS)
	}

	for _, a := range rel.Assets {
		name := strings.ToLower(a.Name)
		if strings.Contains(name, "mono") {
			continue
		}
		ok := true
		for _, w := range want {
			if !strings.Contains(name, w) {
				ok = false
				break
			}
		}
		if ok {
			return a.Name, a.URL, nil
		}
	}
	return "", "", fmt.Errorf("no Godot build for %s in release %s", runtime.GOOS, rel.TagName)
}

func download(url, dest string) error {
	resp, err := http.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download returned %s", resp.Status)
	}

	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, resp.Body)
	return err
}

func unzipExecutable(zipPath, dest string) (string, error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", err
	}
	defer r.Close()

	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := strings.ToLower(f.Name)
		if runtime.GOOS == "windows" && !strings.HasSuffix(name, ".exe") {
			continue
		}
		if runtime.GOOS == "linux" && strings.HasSuffix(name, ".exe") {
			continue
		}

		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		out := filepath.Join(dest, filepath.Base(f.Name))
		w, err := os.Create(out)
		if err != nil {
			rc.Close()
			return "", err
		}
		_, err = io.Copy(w, rc)
		rc.Close()
		w.Close()
		if err != nil {
			return "", err
		}
		return out, nil
	}
	return "", fmt.Errorf("no executable found inside %s", zipPath)
}
