package game

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"collab/internal/config"
)

// GodotVersion is the engine every game made with collab uses. Everyone on a
// team must run the same version, or opening the project upgrades and resaves
// files and the team gets noisy diffs and conflicts. Change it deliberately,
// together with templates/game/AGENTS.md.
const GodotVersion = "4.7.2"

// godotTag is the GitHub release the installer downloads.
const godotTag = GodotVersion + "-stable"

// FindGodot returns the engine binary at GodotVersion: the configured one, or
// one on PATH. A different version counts as not found, so PLAY installs the
// pinned one.
func FindGodot(cfg *config.Config) (string, error) {
	var candidates []string
	if cfg.GodotPath != "" {
		candidates = append(candidates, cfg.GodotPath)
	}
	for _, name := range []string{"godot", "godot4", "Godot"} {
		if p, err := exec.LookPath(name); err == nil {
			candidates = append(candidates, p)
		}
	}
	if runtime.GOOS == "darwin" {
		candidates = append(candidates, "/Applications/Godot.app/Contents/MacOS/Godot")
	}
	found := false
	for _, p := range candidates {
		if _, err := os.Stat(p); err != nil {
			continue
		}
		found = true
		if IsPinnedGodot(p) {
			return p, nil
		}
	}
	if found {
		return "", fmt.Errorf("godot %s not found (only other versions)", GodotVersion)
	}
	return "", fmt.Errorf("godot not found")
}

var (
	versionMu    sync.Mutex
	versionCache = map[string]bool{} // path|mtime -> is pinned version
)

// IsPinnedGodot reports whether the binary at path is GodotVersion. Official
// builds carry the version in their file name; anything else is asked with
// --version, and the answer is cached until the file changes.
func IsPinnedGodot(path string) bool {
	if strings.Contains(strings.ToLower(filepath.Base(path)), "v"+godotTag) {
		return true
	}
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	key := path + "|" + info.ModTime().String()
	versionMu.Lock()
	ok, cached := versionCache[key]
	versionMu.Unlock()
	if cached {
		return ok
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := Quiet(exec.CommandContext(ctx, path, "--version")).Output()
	ok = err == nil && versionMatches(string(out))

	versionMu.Lock()
	versionCache[key] = ok
	versionMu.Unlock()
	return ok
}

// versionMatches reads `godot --version` output, e.g.
// "4.7.2.stable.official.abc1234". Only stable builds count.
func versionMatches(out string) bool {
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), GodotVersion+".stable") {
			return true
		}
	}
	return false
}

// PlayDetached starts the game in its own window.
func PlayDetached(godot, dir string) error {
	cmd := Quiet(exec.Command(godot, "--path", dir))
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() // reaped when it closes, so it leaves no zombie on Unix
	return nil
}

type release struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

// InstallGodot downloads the pinned engine (GodotVersion) into the config
// directory.
func InstallGodot(cfg *config.Config) (string, error) {
	rel, err := pinnedRelease()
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
	var exe string
	if runtime.GOOS == "darwin" {
		exe, err = unzipApp(zipPath, dir)
	} else {
		exe, err = unzipExecutable(zipPath, dir)
	}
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

func pinnedRelease() (*release, error) {
	req, err := http.NewRequest(http.MethodGet, "https://api.github.com/repos/godotengine/godot/releases/tags/"+godotTag, nil)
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
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "windows/amd64":
		want = []string{"win64", ".exe.zip"}
	case "windows/arm64":
		want = []string{"windows_arm64", ".exe.zip"}
	case "linux/amd64":
		want = []string{"linux.x86_64", ".zip"}
	case "linux/arm64":
		want = []string{"linux.arm64", ".zip"}
	case "darwin/amd64", "darwin/arm64":
		want = []string{"macos.universal", ".zip"}
	default:
		return "", "", fmt.Errorf("no automatic install for %s/%s", runtime.GOOS, runtime.GOARCH)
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
		if runtime.GOOS == "windows" && (!strings.HasSuffix(name, ".exe") || strings.Contains(name, "_console")) {
			continue // the _console.exe beside the editor opens a console window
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

// unzipApp unpacks the macOS build, a whole Godot.app, into dest (replacing
// one left there before) and returns the engine binary inside it.
func unzipApp(zipPath, dest string) (string, error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", err
	}
	defer r.Close()

	root := filepath.Clean(dest) + string(os.PathSeparator)
	exe := ""
	for _, f := range r.File {
		out := filepath.Join(dest, f.Name)
		if !strings.HasPrefix(out, root) {
			return "", fmt.Errorf("bad path %q inside %s", f.Name, zipPath)
		}
		top := strings.SplitN(filepath.ToSlash(f.Name), "/", 2)[0]
		if strings.HasSuffix(top, ".app") && exe == "" {
			os.RemoveAll(filepath.Join(dest, top)) // an older unpack
			exe = filepath.Join(dest, top, "Contents", "MacOS", strings.TrimSuffix(top, ".app"))
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(out, 0o755); err != nil {
				return "", err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return "", err
		}
		if err := writeZipEntry(f, out); err != nil {
			return "", err
		}
	}
	if exe == "" {
		return "", fmt.Errorf("no app found inside %s", zipPath)
	}
	if _, err := os.Stat(exe); err != nil {
		return "", fmt.Errorf("no engine found inside %s: %v", zipPath, err)
	}
	return exe, nil
}

// writeZipEntry writes one file, or symlink, from the archive to out,
// keeping its permissions.
func writeZipEntry(f *zip.File, out string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	if f.Mode()&os.ModeSymlink != 0 {
		target, err := io.ReadAll(rc)
		if err != nil {
			return err
		}
		os.Remove(out)
		return os.Symlink(string(target), out)
	}
	mode := f.Mode().Perm()
	if mode == 0 {
		mode = 0o644
	}
	w, err := os.OpenFile(out, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(w, rc); err != nil {
		w.Close()
		return err
	}
	return w.Close()
}
