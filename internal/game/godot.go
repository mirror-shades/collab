package game

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/hex"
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

// ProjectEngine is the Godot version, major.minor ("4.6"), that the project
// in dir was last saved with: the version in config/features of its
// project.godot. "" when it doesn't say.
func ProjectEngine(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, "project.godot"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		v, ok := strings.CutPrefix(strings.TrimSpace(line), "config/features=")
		if !ok {
			continue
		}
		for _, f := range strings.Split(v, ",") {
			f = strings.Trim(strings.TrimSpace(f), `PackedStringArray()"`)
			if major, minor, ok := majorMinor(f); ok {
				return fmt.Sprintf("%d.%d", major, minor)
			}
		}
	}
	return ""
}

// majorMinor reads "4.6" (and only that shape) as 4 and 6.
func majorMinor(v string) (major, minor int, ok bool) {
	a, b, found := strings.Cut(v, ".")
	if !found {
		return 0, 0, false
	}
	if _, err := fmt.Sscanf(a+" "+b, "%d %d", &major, &minor); err != nil {
		return 0, 0, false
	}
	return major, minor, fmt.Sprintf("%d.%d", major, minor) == v
}

// EngineNote says what running the game in dir with GodotVersion will do
// when the project was saved with another Godot: an older one gets some of
// its files updated (changes the person will see as work to submit), a
// newer one may not run right. "" when the versions match or it can't tell.
func EngineNote(dir string) string {
	have := ProjectEngine(dir)
	hMajor, hMinor, ok := majorMinor(have)
	if !ok {
		return ""
	}
	pMajor, pMinor, _ := majorMinor(GodotVersion[:strings.LastIndex(GodotVersion, ".")])
	switch {
	case hMajor < pMajor || hMajor == pMajor && hMinor < pMinor:
		return fmt.Sprintf("This game was made with Godot %s and collab runs %s, so Godot may update some of its files. "+
			"Those updates show up as changes: let your assistant commit them with your next task.", have, GodotVersion)
	case hMajor > pMajor || hMinor > pMinor:
		return fmt.Sprintf("This game was saved with Godot %s, newer than collab's %s, so parts of it may not work. "+
			"collab needs updating to run it properly.", have, GodotVersion)
	}
	return ""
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
	sumsURL, err := pickSums(rel)
	if err != nil {
		return "", err
	}
	sums, err := fetchSums(sumsURL)
	if err != nil {
		return "", err
	}
	want, err := parseSums(sums, assetName)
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
	if err := download(assetURL, zipPath, want); err != nil {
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

// sumsName is the checksum list Godot publishes with every release: lines of
// "<sha512 hex>  <file name>".
const sumsName = "SHA512-SUMS.txt"

// pickSums returns the download URL of the release's checksum list.
func pickSums(rel *release) (string, error) {
	for _, a := range rel.Assets {
		if strings.EqualFold(a.Name, sumsName) {
			return a.URL, nil
		}
	}
	return "", fmt.Errorf("release %s has no %s to check the download against", rel.TagName, sumsName)
}

// fetchSums downloads the checksum list (a few KB).
func fetchSums(url string) (string, error) {
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s download returned %s", sumsName, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// parseSums finds name's SHA-512 in a checksum list.
func parseSums(sums, name string) ([]byte, error) {
	for _, line := range strings.Split(sums, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		// sha512sum marks binary mode with a "*" before the name
		if strings.TrimPrefix(fields[1], "*") != name {
			continue
		}
		sum, err := hex.DecodeString(fields[0])
		if err != nil || len(sum) != sha512.Size {
			return nil, fmt.Errorf("%s has a malformed checksum for %s", sumsName, name)
		}
		return sum, nil
	}
	return nil, fmt.Errorf("%s has no checksum for %s", sumsName, name)
}

// download fetches url to dest, checking its SHA-512 against want on the
// way. It writes to a temporary file beside dest and renames it into place
// only once the whole file arrived and matched, so a failed or tampered
// download never leaves a zip behind.
func download(url, dest string, want []byte) error {
	// generous: the engine zips are 60-100 MB, on any connection
	client := &http.Client{Timeout: 15 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download returned %s", resp.Status)
	}

	f, err := os.CreateTemp(filepath.Dir(dest), filepath.Base(dest)+".*.part")
	if err != nil {
		return err
	}
	tmp := f.Name()
	done := false
	defer func() {
		if !done {
			f.Close()
			os.Remove(tmp)
		}
	}()

	h := sha512.New()
	if _, err := io.Copy(io.MultiWriter(f, h), resp.Body); err != nil {
		return fmt.Errorf("download of %s failed: %v", filepath.Base(dest), err)
	}
	if err := f.Close(); err != nil {
		return err
	}
	if got := h.Sum(nil); !bytes.Equal(got, want) {
		return fmt.Errorf("download of %s is corrupt or was tampered with: SHA-512 %x, %s says %x",
			filepath.Base(dest), got, sumsName, want)
	}
	if err := os.Rename(tmp, dest); err != nil {
		return err
	}
	done = true
	return nil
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
//
// The bundle holds relative symlinks (inside Frameworks), so the archive's
// symlinks are kept, but none may lead out of dest: a symlink target must be
// relative and stay inside dest, symlinks are only made after every file
// and folder is written (so nothing is ever written through one), and a
// file is never written below a symlink already on disk.
func unzipApp(zipPath, dest string) (string, error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", err
	}
	defer r.Close()

	dest = filepath.Clean(dest)
	exe := ""
	type link struct{ path, target string }
	var links []link
	for _, f := range r.File {
		out := filepath.Join(dest, f.Name)
		if !within(dest, out) {
			return "", fmt.Errorf("bad path %q inside %s", f.Name, zipPath)
		}
		if out == dest {
			continue // a "./" entry
		}
		top := strings.SplitN(filepath.ToSlash(f.Name), "/", 2)[0]
		if strings.HasSuffix(top, ".app") && exe == "" {
			os.RemoveAll(filepath.Join(dest, top)) // an older unpack
			exe = filepath.Join(dest, top, "Contents", "MacOS", strings.TrimSuffix(top, ".app"))
		}
		if err := noLinkBelow(dest, out); err != nil {
			return "", fmt.Errorf("bad path %q inside %s: %v", f.Name, zipPath, err)
		}
		switch {
		case f.Mode()&os.ModeSymlink != 0:
			target, err := readLinkTarget(f)
			if err != nil {
				return "", err
			}
			if err := checkLinkTarget(dest, out, target); err != nil {
				return "", fmt.Errorf("bad symlink %q inside %s: %v", f.Name, zipPath, err)
			}
			links = append(links, link{out, target})
		case f.FileInfo().IsDir():
			if err := os.MkdirAll(out, 0o755); err != nil {
				return "", err
			}
		default:
			if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
				return "", err
			}
			if err := writeZipEntry(f, out); err != nil {
				return "", err
			}
		}
	}

	// the links last, once nothing more is written
	made := make([]string, 0, len(links))
	undo := func() {
		for _, p := range made {
			os.Remove(p)
		}
	}
	for _, l := range links {
		if err := os.MkdirAll(filepath.Dir(l.path), 0o755); err != nil {
			undo()
			return "", err
		}
		os.Remove(l.path)
		if err := os.Symlink(l.target, l.path); err != nil {
			undo()
			return "", err
		}
		made = append(made, l.path)
	}
	// one link can pass through another ("a/../.." where a is itself a
	// link), so with all of them in place, follow each one for real
	for _, l := range links {
		if _, err := resolveInside(dest, filepath.Dir(l.path), l.target, 0); err != nil {
			undo()
			rel, _ := filepath.Rel(dest, l.path)
			return "", fmt.Errorf("bad symlink %q inside %s: %v", filepath.ToSlash(rel), zipPath, err)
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

// within reports whether p is root or below it.
func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel))
}

// noLinkBelow refuses p if any folder between root and p is a symlink,
// which would let a write land outside root.
func noLinkBelow(root, p string) error {
	rel, err := filepath.Rel(root, filepath.Dir(p))
	if err != nil || rel == "." {
		return err
	}
	cur := root
	for _, part := range strings.Split(rel, string(os.PathSeparator)) {
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if err != nil {
			return nil // not there yet, so nothing below it is either
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("it is below the symlink %s", cur)
		}
	}
	return nil
}

// readLinkTarget reads a symlink entry's target, which is its content.
func readLinkTarget(f *zip.File) (string, error) {
	rc, err := f.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, 4097))
	if err != nil {
		return "", err
	}
	if len(b) == 0 || len(b) > 4096 {
		return "", fmt.Errorf("symlink %q has an empty or overlong target", f.Name)
	}
	return string(b), nil
}

// checkLinkTarget refuses a target that is absolute or, read as written,
// leads out of root.
func checkLinkTarget(root, link, target string) error {
	if isAbsAnywhere(target) {
		return fmt.Errorf("absolute target %q", target)
	}
	if !within(root, filepath.Join(filepath.Dir(link), target)) {
		return fmt.Errorf("target %q leads outside %s", target, root)
	}
	return nil
}

// isAbsAnywhere catches absolute paths in either OS's spelling.
func isAbsAnywhere(p string) bool {
	return filepath.IsAbs(p) || filepath.VolumeName(p) != "" ||
		strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) ||
		hasDriveLetter(p) // VolumeName only knows C: on Windows itself
}

// hasDriveLetter reports a Windows drive prefix such as C: or c:.
func hasDriveLetter(p string) bool {
	return len(p) >= 2 && p[1] == ':' &&
		(p[0] >= 'a' && p[0] <= 'z' || p[0] >= 'A' && p[0] <= 'Z')
}

// resolveInside follows target from dir the way the OS would, through any
// symlinks on the way, and fails if a step leaves root.
func resolveInside(root, dir, target string, hops int) (string, error) {
	if hops > 40 {
		return "", fmt.Errorf("too many levels of symlinks")
	}
	if isAbsAnywhere(target) {
		return "", fmt.Errorf("absolute target %q", target)
	}
	cur := dir
	for _, part := range strings.Split(filepath.ToSlash(target), "/") {
		switch part {
		case "", ".":
			continue
		case "..":
			cur = filepath.Dir(cur)
		default:
			cur = filepath.Join(cur, part)
			fi, err := os.Lstat(cur)
			if err == nil && fi.Mode()&os.ModeSymlink != 0 {
				next, err := os.Readlink(cur)
				if err != nil {
					return "", err
				}
				if cur, err = resolveInside(root, filepath.Dir(cur), next, hops+1); err != nil {
					return "", err
				}
			}
		}
		if !within(root, cur) {
			return "", fmt.Errorf("target %q leads outside %s", target, root)
		}
	}
	return cur, nil
}

// writeZipEntry writes one regular file from the archive to out, keeping
// its permissions.
func writeZipEntry(f *zip.File, out string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	mode := f.Mode().Perm()
	if mode == 0 {
		mode = 0o644
	}
	// never write through whatever is already at out (a symlink, say)
	os.Remove(out)
	w, err := os.OpenFile(out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(w, rc); err != nil {
		w.Close()
		return err
	}
	return w.Close()
}
