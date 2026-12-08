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
)

// Git runs a git command with the terminal attached.
func Git(dir string, args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// GitOut runs a git command and returns its trimmed output.
func GitOut(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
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
	cmd := exec.Command("git", "clone", repoURL, dir)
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

	cmd := exec.Command("git", "credential", "approve")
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
