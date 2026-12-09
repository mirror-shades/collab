// Package update finds a newer collab on the project's GitHub releases and
// puts it in place of the running one.
//
// A release (see .github/workflows/build.yml) holds one download per
// platform, collab-<tag>-<platform>.<ext>, and SHA256SUMS listing them.
// Only published releases count: GitHub's "latest" skips drafts and
// prereleases. A download is used only if its SHA-256 matches SHA256SUMS.
//
// Replacing a running program differs per system:
//
//   - Windows will not overwrite a running .exe but will rename it, so the
//     old one moves aside to collab.exe.old (removed on the next start by
//     Cleanup) and the new one takes its name.
//   - Linux lets a new file be renamed over the running one.
//   - macOS: the whole collab.app is swapped for the new one.
//
// The program keeps its path, so desktop shortcuts still work.
package update

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Sums is the name of the checksum file in each release.
const Sums = "SHA256SUMS"

// Source is where releases are looked for.
type Source struct {
	Repo   string       // owner/name on GitHub
	API    string       // default https://api.github.com
	Client *http.Client // default: one with a timeout
	GOOS   string       // default runtime.GOOS
	GOARCH string       // default runtime.GOARCH
}

// Release is a newer version than the running one, with a download for
// this system.
type Release struct {
	Version string `json:"version"` // its tag, e.g. v0.3.0
	URL     string `json:"url"`     // its page on GitHub

	asset    string // file name of the download for this system
	assetURL string
	sumsURL  string
}

func (s Source) goos() string {
	if s.GOOS != "" {
		return s.GOOS
	}
	return runtime.GOOS
}

func (s Source) goarch() string {
	if s.GOARCH != "" {
		return s.GOARCH
	}
	return runtime.GOARCH
}

func (s Source) client() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	return &http.Client{Timeout: 10 * time.Minute}
}

// Platform is the name releases give the system, or "" if they have no
// download for it.
func Platform(goos, goarch string) string {
	switch goos + "/" + goarch {
	case "windows/amd64":
		return "windows-x64"
	case "darwin/arm64":
		return "macos-arm64"
	case "linux/amd64":
		return "linux-x64"
	}
	return ""
}

// AssetName is the download a release with this tag has for platform.
func AssetName(tag, platform string) string {
	name := "collab-" + tag + "-" + platform
	switch {
	case strings.HasPrefix(platform, "windows"):
		return name + ".exe"
	case strings.HasPrefix(platform, "macos"):
		return name + ".zip"
	default:
		return name + ".tar.gz"
	}
}

// parse reads v1.2.3 (the v and trailing parts optional) as numbers. A
// version with a suffix (v1.2.3-rc1) or anything else is not parsed.
func parse(v string) ([3]int, bool) {
	var n [3]int
	parts := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if len(parts) == 0 || len(parts) > 3 {
		return n, false
	}
	for i, p := range parts {
		x, err := strconv.Atoi(p)
		if err != nil || x < 0 {
			return n, false
		}
		n[i] = x
	}
	return n, true
}

// Valid reports whether v is a release version, as opposed to a
// developer's build ("dev") that should never update itself.
func Valid(v string) bool {
	_, ok := parse(v)
	return ok
}

// Newer reports whether version a is newer than b. Unparseable versions
// are never newer, nor anything newer than them.
func Newer(a, b string) bool {
	x, ok1 := parse(a)
	y, ok2 := parse(b)
	if !ok1 || !ok2 {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return false
}

func (s Source) get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "collab-updater")
	req.Header.Set("Accept", "application/vnd.github+json, application/octet-stream")
	return s.client().Do(req)
}

// Latest returns the newest published release if it is newer than current
// and has a download for this system; nil if there is none.
func (s Source) Latest(ctx context.Context, current string) (*Release, error) {
	platform := Platform(s.goos(), s.goarch())
	if !Valid(current) || platform == "" || s.Repo == "" {
		return nil, nil
	}
	api := s.API
	if api == "" {
		api = "https://api.github.com"
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	resp, err := s.get(ctx, strings.TrimRight(api, "/")+"/repos/"+s.Repo+"/releases/latest")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil // nothing published yet
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	var body struct {
		Tag    string `json:"tag_name"`
		URL    string `json:"html_url"`
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("could not read the release: %v", err)
	}
	if !Newer(body.Tag, current) {
		return nil, nil
	}
	rel := &Release{Version: body.Tag, URL: body.URL, asset: AssetName(body.Tag, platform)}
	for _, a := range body.Assets {
		switch a.Name {
		case rel.asset:
			rel.assetURL = a.URL
		case Sums:
			rel.sumsURL = a.URL
		}
	}
	if rel.assetURL == "" || rel.sumsURL == "" {
		return nil, nil // not built for this system, or cannot be checked
	}
	return rel, nil
}

// sum is the SHA-256 SHA256SUMS lists for name.
func (s Source) sum(ctx context.Context, rel *Release) (string, error) {
	resp, err := s.get(ctx, rel.sumsURL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("could not get %s: %s", Sums, resp.Status)
	}
	sc := bufio.NewScanner(io.LimitReader(resp.Body, 1<<20))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == rel.asset {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("%s does not list %s", Sums, rel.asset)
}

// download saves the release's download in dir and checks it against
// SHA256SUMS. The caller removes the file.
func (s Source) download(ctx context.Context, rel *Release, dir string) (string, error) {
	want, err := s.sum(ctx, rel)
	if err != nil {
		return "", err
	}
	resp, err := s.get(ctx, rel.assetURL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("could not download %s: %s", rel.asset, resp.Status)
	}
	f, err := os.CreateTemp(dir, ".collab-update-*")
	if err != nil {
		return "", writeErr(dir, err)
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), resp.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && hex.EncodeToString(h.Sum(nil)) != want {
		err = fmt.Errorf("the download of %s was damaged (its checksum does not match)", rel.asset)
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func writeErr(dir string, err error) error {
	if errors.Is(err, os.ErrPermission) {
		return fmt.Errorf("collab cannot write to %s, so it cannot update itself there: download the new version instead", dir)
	}
	return err
}

// Target is what an update replaces for the program at exe: the program
// itself, or on macOS the collab.app it is in.
func (s Source) Target(exe string) string {
	if s.goos() == "darwin" {
		// collab.app/Contents/MacOS/collab
		app := filepath.Dir(filepath.Dir(filepath.Dir(exe)))
		if strings.HasSuffix(app, ".app") {
			return app
		}
	}
	return exe
}

// Install downloads rel, checks it, and puts it in place of the program
// at exe (the running one, from Executable). Run the new one with Restart.
func (s Source) Install(ctx context.Context, rel *Release, exe string) error {
	target := s.Target(exe)
	dir := filepath.Dir(target)
	file, err := s.download(ctx, rel, dir)
	if err != nil {
		return err
	}
	defer os.Remove(file)
	switch s.goos() {
	case "windows":
		return swapRunning(file, target)
	case "darwin":
		if target == exe {
			return fmt.Errorf("collab is not inside collab.app, so it cannot update itself: download the new version instead")
		}
		return installZip(file, target)
	default:
		return installTarGz(file, target)
	}
}

// swapRunning puts file in place of exe, which may be running: Windows
// renames a running program but will not delete or overwrite it.
func swapRunning(file, exe string) error {
	old := exe + ".old"
	os.Remove(old) // left by the last update, if its cleanup failed
	if err := os.Rename(exe, old); err != nil {
		return writeErr(filepath.Dir(exe), err)
	}
	if err := os.Rename(file, exe); err != nil {
		os.Rename(old, exe) // put it back
		return err
	}
	return nil
}

// installTarGz puts the program in the archive in place of exe.
func installTarGz(archive, exe string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("the download is not a .tar.gz: %v", err)
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return fmt.Errorf("the download has no collab program in it")
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg || filepath.Base(h.Name) != "collab" {
			continue
		}
		out, err := os.CreateTemp(filepath.Dir(exe), ".collab-new-*")
		if err != nil {
			return writeErr(filepath.Dir(exe), err)
		}
		_, err = io.Copy(out, tr)
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err == nil {
			err = os.Chmod(out.Name(), 0o755)
		}
		if err == nil {
			err = os.Rename(out.Name(), exe) // a running program can be replaced this way
		}
		if err != nil {
			os.Remove(out.Name())
		}
		return err
	}
}

// installZip unpacks the collab.app in the archive next to app, then swaps
// the two bundles.
func installZip(archive, app string) error {
	tmp, err := os.MkdirTemp(filepath.Dir(app), ".collab-new-*")
	if err != nil {
		return writeErr(filepath.Dir(app), err)
	}
	defer os.RemoveAll(tmp)
	if err := unzip(archive, tmp); err != nil {
		return err
	}
	fresh := filepath.Join(tmp, "collab.app")
	if _, err := os.Stat(filepath.Join(fresh, "Contents")); err != nil {
		return fmt.Errorf("the download has no collab.app in it")
	}
	old := app + ".old"
	os.RemoveAll(old)
	if err := os.Rename(app, old); err != nil {
		return writeErr(filepath.Dir(app), err)
	}
	if err := os.Rename(fresh, app); err != nil {
		os.Rename(old, app)
		return err
	}
	os.RemoveAll(old) // macOS lets a running program's files go
	return nil
}

// unzip extracts archive into dir, keeping file modes and symbolic links
// (an app bundle's frameworks use them) and refusing paths that leave dir.
func unzip(archive, dir string) error {
	r, err := zip.OpenReader(archive)
	if err != nil {
		return fmt.Errorf("the download is not a .zip: %v", err)
	}
	defer r.Close()
	for _, f := range r.File {
		p := filepath.Join(dir, filepath.FromSlash(f.Name))
		if rel, err := filepath.Rel(dir, p); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("the download has a bad path in it: %s", f.Name)
		}
		mode := f.Mode()
		switch {
		case mode.IsDir():
			if err := os.MkdirAll(p, 0o755); err != nil {
				return err
			}
			continue
		case mode&os.ModeSymlink != 0:
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return err
			}
			rc, err := f.Open()
			if err != nil {
				return err
			}
			target, err := io.ReadAll(io.LimitReader(rc, 4096))
			rc.Close()
			if err != nil {
				return err
			}
			if err := os.Symlink(string(target), p); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode.Perm()|0o200)
		if err != nil {
			rc.Close()
			return err
		}
		_, err = io.Copy(out, rc)
		rc.Close()
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// Cleanup removes what an earlier update left beside the program at exe.
// Call it on start: on Windows the old program can only go once it has
// stopped.
func (s Source) Cleanup(exe string) {
	target := s.Target(exe)
	os.RemoveAll(target + ".old")
	leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(target), ".collab-update-*"))
	more, _ := filepath.Glob(filepath.Join(filepath.Dir(target), ".collab-new-*"))
	for _, p := range append(leftovers, more...) {
		if info, err := os.Stat(p); err == nil && time.Since(info.ModTime()) > time.Hour {
			os.RemoveAll(p) // not another copy's update in progress
		}
	}
}

// Restart starts the program at exe (just updated) again; the caller then
// quits.
func (s Source) Restart(exe string) error {
	if s.goos() == "darwin" {
		if app := s.Target(exe); app != exe {
			return exec.Command("open", "-n", app).Start()
		}
	}
	return exec.Command(exe).Start()
}

// Executable is the running program's path, with links followed.
func Executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}
