package game

import (
	"bufio"
	"bytes"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"collab/internal/config"
)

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
	if t := Tracking(dir); t != "" {
		return t
	}
	return MainRef(dir)
}

// Tracking is the server branch this one tracks, or "" when it tracks none.
func Tracking(dir string) string {
	out, err := GitOut(dir, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}")
	if err != nil {
		return ""
	}
	return out
}

// MainRef is the game's main branch as last fetched from the server:
// origin/main, or origin/master in an older game, or "" when neither is there.
func MainRef(dir string) string {
	for _, cand := range []string{"origin/main", "origin/master"} {
		if _, err := GitOut(dir, "rev-parse", "--verify", "--quiet", cand); err == nil {
			return cand
		}
	}
	return ""
}

// Behind counts commits the local branch is missing.
func Behind(dir, upstream string) (int, error) {
	out, err := GitOut(dir, "rev-list", "--count", "HEAD.."+upstream)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(out)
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
	// git credential reads one key=value per line: a line break in either
	// would let it smuggle in other keys (another host, say)
	if strings.ContainsAny(username, "\r\n") || strings.ContainsAny(token, "\r\n") {
		return fmt.Errorf("the forge user or token contains a line break")
	}

	if out, _ := GitOut("", "config", "--global", "credential.helper"); out == "" {
		helper := "store"
		switch runtime.GOOS {
		case "windows":
			helper = "manager"
		case "darwin":
			helper = "osxkeychain"
		default:
			if p := libsecretHelper(); p != "" {
				helper = p // the desktop keyring instead of a plain-text file
			}
		}
		if err := GitRun("", "config", "--global", "credential.helper", helper); err != nil {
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

// SetIdentity sets who commits in dir, for that repository only: the
// global git name and email (often someone's GitHub identity) stay out of
// it.
func SetIdentity(dir, name, email string) error {
	if err := GitRun(dir, "config", "--local", "user.name", name); err != nil {
		return err
	}
	return GitRun(dir, "config", "--local", "user.email", email)
}

// LFSReady reports whether Git LFS is installed and switched on for this
// person's git. Git for Windows comes with it on; git-lfs from Homebrew or a
// Linux package manager needs `git lfs install` once, which this runs. Without
// LFS, git quietly commits art as plain files, and downloads get small text
// pointers instead of the art.
func LFSReady() bool {
	if _, err := GitOut("", "lfs", "version"); err != nil {
		return false
	}
	if out, _ := GitOut("", "config", "--get", "filter.lfs.process"); out != "" {
		return true
	}
	return GitRun("", "lfs", "install", "--skip-repo") == nil
}

// VerifyLocks makes pushes from dir check the server's LFS locks first, so a
// change to art someone else has locked is stopped before it uploads (and
// git-lfs stops suggesting it on every push). Without an origin it does
// nothing.
func VerifyLocks(dir string) error {
	remote := RemoteURL(dir)
	if remote == "" {
		return nil
	}
	return GitRun(dir, "config", "--local", "lfs."+LFSEndpoint(remote)+".locksverify", "true")
}

// LFSEndpoint is where git-lfs talks to the server for a remote: the clone
// URL with .git, then /info/lfs.
func LFSEndpoint(remote string) string {
	remote = strings.TrimRight(remote, "/")
	if !strings.HasSuffix(remote, ".git") {
		remote += ".git"
	}
	return remote + "/info/lfs"
}

// ForgetCredentials removes the forge login that ConfigureCredentials
// stored, leaving git's settings and every other login alone.
func ForgetCredentials(forgeURL, username string) error {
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
	in := fmt.Sprintf("protocol=%s\nhost=%s\n", u.Scheme, u.Host)
	if username != "" {
		in += "username=" + username + "\n"
	}
	cmd := Quiet(exec.Command("git", "credential", "reject"))
	cmd.Stdin = strings.NewReader(in + "\n")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git credential reject: %v %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// Change is one entry in the project history.
type Change struct {
	Hash    string `json:"hash"`
	Author  string `json:"author"`
	When    string `json:"when"` // when it was committed, RFC 3339 with the committer's offset
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

// History returns the latest commits on the current branch, newest first.
func History(dir string, n int) ([]Change, error) {
	const sep, end = "\x1f", "\x1e"
	out, err := GitOut(dir, "log", "-n", strconv.Itoa(n), "--no-merges",
		// %cI, not %cr: "3 hours ago" is counted from this computer's
		// clock, so two people with clocks apart saw different times
		"--format=%h"+sep+"%an"+sep+"%cI"+sep+"%s"+sep+"%b"+end)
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

// FetchQuiet fetches origin (pruning deleted branches) without printing
// anything, for the window.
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
// that is not on the forge gets "" and has no task board.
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

// libsecretHelper finds git's keyring helper on Linux, which distributions
// ship but don't put on PATH: in git's own exec path (Fedora, Arch) or
// among its docs, to be compiled (Debian, Ubuntu). It returns the helper's
// full path, or "" when there is none or no keyring service is running to
// keep secrets in.
func libsecretHelper() string {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		return "" // no session bus, so no keyring (a server, a bare SSH login)
	}
	const name = "git-credential-libsecret"
	dirs := []string{
		"/usr/share/doc/git/contrib/credential/libsecret",
		"/usr/lib/git-core",
		"/usr/libexec/git-core",
	}
	if out, err := GitOut("", "--exec-path"); err == nil && out != "" {
		dirs = append([]string{out}, dirs...)
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	for _, d := range dirs {
		p := filepath.Join(d, name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// GitStream runs a git command and hands each progress line it writes to
// line as it comes (git and git-lfs redraw a progress line with \r, so each
// redraw counts as a line). git-lfs is told to show progress even though
// no terminal is watching. On failure the error carries git's last lines.
func GitStream(dir string, line func(string), args ...string) error {
	cmd := Quiet(exec.Command("git", args...))
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_LFS_FORCE_PROGRESS=1")
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	var last []string
	r := bufio.NewReader(stderr)
	var cur []byte
	flush := func() {
		if s := strings.TrimSpace(string(cur)); s != "" {
			line(s)
			if last = append(last, s); len(last) > 4 {
				last = last[1:]
			}
		}
		cur = cur[:0]
	}
	for {
		b, err := r.ReadByte()
		if err != nil {
			flush()
			break
		}
		if b == '\r' || b == '\n' {
			flush()
			continue
		}
		cur = append(cur, b)
	}
	if err := cmd.Wait(); err != nil {
		if len(last) > 0 {
			return fmt.Errorf("%s", strings.Join(last, "\n"))
		}
		return err
	}
	return nil
}
