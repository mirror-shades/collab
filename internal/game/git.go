package game

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"

	"collab/internal/config"
)

// Git runs a git command with the terminal attached.
func Git(dir string, args ...string) error {
	cmd := Quiet(exec.Command("git", args...))
	cmd.Dir = dir
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// GitOut runs a git command and returns its trimmed output.
func GitOut(dir string, args ...string) (string, error) {
	cmd := Quiet(exec.Command("git", args...))
	cmd.Dir = dir
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// GitRun runs a git command without a terminal. On failure the error
// carries what git printed, so a window can show it.
func GitRun(dir string, args ...string) error {
	cmd := Quiet(exec.Command("git", args...))
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return fmt.Errorf("%s", lastLines(msg, 4))
		}
		return err
	}
	return nil
}

// lastLines keeps the end of a long message.
func lastLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// IsRepo reports whether dir is inside a git work tree.
func IsRepo(dir string) bool {
	out, err := GitOut(dir, "rev-parse", "--is-inside-work-tree")
	return err == nil && out == "true"
}

// IsDirty reports whether there are uncommitted changes.
func IsDirty(dir string) (bool, error) {
	out, err := GitOut(dir, "status", "--porcelain")
	if err != nil {
		return false, err
	}
	return out != "", nil
}

// Upstream finds the branch this one tracks, falling back to origin/main or origin/master.
func Upstream(dir string) string {
	if out, err := GitOut(dir, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}"); err == nil && out != "" {
		return out
	}
	for _, cand := range []string{"origin/main", "origin/master"} {
		if _, err := GitOut(dir, "rev-parse", "--verify", cand); err == nil {
			return cand
		}
	}
	return ""
}

// Fetch downloads new commits without touching the working tree.
func Fetch(dir string) error {
	return Git(dir, "fetch", "--prune", "--quiet")
}

// Behind counts commits the local branch is missing.
func Behind(dir, upstream string) (int, error) {
	out, err := GitOut(dir, "rev-list", "--count", "HEAD.."+upstream)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(out)
}

// Pull fast-forwards the current branch.
func Pull(dir string) error {
	return Git(dir, "pull", "--ff-only")
}

// Stash saves uncommitted changes, including untracked files.
func Stash(dir string) error {
	return Git(dir, "stash", "push", "-u", "-m", "collab auto-stash")
}

// StashPop restores stashed changes.
func StashPop(dir string) error {
	return Git(dir, "stash", "pop")
}

// Branch is the current branch name.
func Branch(dir string) string {
	out, _ := GitOut(dir, "rev-parse", "--abbrev-ref", "HEAD")
	return out
}

// Head is the short hash of the current commit.
func Head(dir string) string {
	out, _ := GitOut(dir, "rev-parse", "--short", "HEAD")
	return out
}

// Clone downloads the game into dir.
func Clone(repoURL, dir string) error {
	cmd := Quiet(exec.Command("git", "clone", repoURL, dir))
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// ConfigureCredentials stores the forge token with git's credential helper
// so clone, pull and push work without ever asking the user for a password.
func ConfigureCredentials(forgeURL, username, token string) error {
	u, err := url.Parse(forgeURL)
	if err != nil {
		return err
	}
	if u.Scheme == "" {
		u.Scheme = "https"
	}
	if u.Host == "" {
		return fmt.Errorf("invalid forge URL %q", forgeURL)
	}

	if out, _ := GitOut("", "config", "--global", "credential.helper"); out == "" {
		helper := "store"
		switch runtime.GOOS {
		case "windows":
			helper = "manager"
		case "darwin":
			helper = "osxkeychain"
		}
		if err := Git("", "config", "--global", "credential.helper", helper); err != nil {
			return err
		}
	}

	cmd := Quiet(exec.Command("git", "credential", "approve"))
	cmd.Stdin = strings.NewReader(fmt.Sprintf(
		"protocol=%s\nhost=%s\nusername=%s\npassword=%s\n\n",
		u.Scheme, u.Host, username, token))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git credential approve: %v %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// Change is one entry in the project history.
type Change struct {
	Hash    string `json:"hash"`
	Author  string `json:"author"`
	When    string `json:"when"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

// History returns the latest commits on the current branch, newest first.
func History(dir string, n int) ([]Change, error) {
	const sep, end = "\x1f", "\x1e"
	out, err := GitOut(dir, "log", "-n", strconv.Itoa(n), "--no-merges",
		"--format=%h"+sep+"%an"+sep+"%cr"+sep+"%s"+sep+"%b"+end)
	if err != nil {
		return nil, err
	}
	var list []Change
	for _, rec := range strings.Split(out, end) {
		f := strings.Split(strings.TrimSpace(rec), sep)
		if len(f) < 5 {
			continue
		}
		list = append(list, Change{Hash: f[0], Author: f[1], When: f[2], Subject: f[3], Body: stripTrailers(f[4])})
	}
	return list, nil
}

// stripTrailers drops "Key: value" trailer lines (Co-Authored-By and
// friends) from the end of a commit body.
func stripTrailers(body string) string {
	lines := strings.Split(strings.TrimSpace(body), "\n")
	for len(lines) > 0 {
		l := strings.TrimSpace(lines[len(lines)-1])
		k, _, ok := strings.Cut(l, ": ")
		if l == "" || (ok && !strings.Contains(k, " ") && strings.Contains(k, "-")) {
			lines = lines[:len(lines)-1]
			continue
		}
		break
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// FetchQuiet is Fetch without a terminal attached, for the window.
func FetchQuiet(dir string) error {
	_, err := GitOut(dir, "fetch", "--prune", "--quiet")
	return err
}

// RemoteURL is where the folder's origin points, or "".
func RemoteURL(dir string) string {
	if dir == "" {
		return ""
	}
	out, err := GitOut(dir, "remote", "get-url", "origin")
	if err != nil {
		return ""
	}
	return out
}

// SameHost reports whether two URLs are on the same server.
func SameHost(a, b string) bool {
	ua, err1 := url.Parse(a)
	ub, err2 := url.Parse(b)
	return err1 == nil && err2 == nil && ua.Host != "" && strings.EqualFold(ua.Host, ub.Host)
}

// SyncRepo points cfg.RepoURL at the open game's repository on the forge,
// so the task board and submitting follow whichever game is open. A game
// that is not on the forge gets "" and uses local tasks.
func SyncRepo(cfg *config.Config) {
	if cfg.Org == "" && cfg.RepoURL != "" {
		// joined under the old one-game invite: the game's owner holds them all
		if u, err := url.Parse(cfg.RepoURL); err == nil {
			if parts := strings.Split(strings.Trim(u.Path, "/"), "/"); len(parts) >= 2 {
				cfg.Org = parts[len(parts)-2]
			}
		}
	}
	cfg.RepoURL = ""
	if cfg.ForgeURL == "" {
		return
	}
	if u := RemoteURL(cfg.GameDir); u != "" && SameHost(u, cfg.ForgeURL) {
		cfg.RepoURL = u
	}
}
