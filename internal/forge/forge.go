// Package forge is a minimal Forgejo/Gitea API client: enough to open a
// pull request and merge it.
package forge

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Client talks to one forge.
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

// PullRequest is the part of a PR response we care about.
type PullRequest struct {
	Index int    `json:"number"`
	Title string `json:"title"`
	URL   string `json:"html_url"`
	State string `json:"state"`
	Head  struct {
		Ref string `json:"ref"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
}

// User is a forge account.
type User struct {
	Login     string `json:"login"`
	FullName  string `json:"full_name"`
	AvatarURL string `json:"avatar_url"`
}

// Name is what to call the person: their display name, else their login.
// Several accounts can share a display name (someone who joined again).
func (u *User) Name() string {
	if u.FullName != "" {
		return u.FullName
	}
	return u.Login
}

// Issue is one task on the board.
type Issue struct {
	Number      int              `json:"number"`
	Title       string           `json:"title"`
	Body        string           `json:"body"`
	State       string           `json:"state"`
	Assignees   []*User          `json:"assignees"`
	PullRequest *json.RawMessage `json:"pull_request"`
}

// Refresh, when set, gets a new token after the forge refuses the current
// one for missing a scope. It is given the token that was refused, and the
// request is retried once with what it returns.
var Refresh func(old string) (string, error)

// New builds a client for a forge URL and token.
func New(baseURL, token string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Token:   token,
		HTTP:    &http.Client{Timeout: 30 * time.Second},
	}
}

// SplitRepoURL turns https://forge/owner/repo.git into its owner and repo.
func SplitRepoURL(repoURL string) (owner, repo string, err error) {
	u, err := url.Parse(repoURL)
	if err != nil {
		return "", "", err
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 {
		return "", "", fmt.Errorf("cannot read owner and name from %q", repoURL)
	}
	owner = parts[len(parts)-2]
	repo = strings.TrimSuffix(parts[len(parts)-1], ".git")
	if owner == "" || repo == "" {
		return "", "", fmt.Errorf("cannot read owner and name from %q", repoURL)
	}
	return owner, repo, nil
}

// repoPath is the API path of a repository, with owner and name escaped.
func repoPath(owner, repo string) string {
	return "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo)
}

// CreatePR opens a pull request from head into base.
func (c *Client) CreatePR(owner, repo, title, head, base, body string) (*PullRequest, error) {
	var pr PullRequest
	err := c.do(http.MethodPost, repoPath(owner, repo)+"/pulls", map[string]any{
		"title": title,
		"head":  head,
		"base":  base,
		"body":  body,
	}, &pr)
	if err != nil {
		return nil, err
	}
	return &pr, nil
}

// OpenPR returns the open pull request from head into base, or nil.
// SUBMIT pressed again after a failed merge must reuse it: the forge refuses
// a second one for the same branch.
func (c *Client) OpenPR(owner, repo, head, base string) (*PullRequest, error) {
	for page := 1; page <= 10; page++ {
		var batch []PullRequest
		path := fmt.Sprintf("%s/pulls?state=open&limit=50&page=%d", repoPath(owner, repo), page)
		if err := c.do(http.MethodGet, path, nil, &batch); err != nil {
			return nil, err
		}
		for i := range batch {
			if batch[i].Head.Ref == head && batch[i].Base.Ref == base {
				return &batch[i], nil
			}
		}
		if len(batch) < 50 {
			break
		}
	}
	return nil, nil
}

// MergePR merges a pull request. It returns a readable error when the
// forge refuses (conflicts, required checks, and so on).
//
// Forgejo answers a successful merge with 200 and an empty body, and a
// refusal with 405 or 409 and {"message": ...}; so any 2xx means merged, and
// the refusal's message comes back as the error.
//
// A pull request opened a moment ago is still being checked for conflicts,
// and Forgejo refuses to merge it with "Please try again later" until the
// check is done; that refusal is retried for a while.
func (c *Client) MergePR(owner, repo string, index int) error {
	path := fmt.Sprintf("%s/pulls/%d/merge", repoPath(owner, repo), index)
	wait := mergeRetryWait
	for try := 1; ; try++ {
		err := c.do(http.MethodPost, path, map[string]any{"Do": "merge"}, nil)
		if err == nil || try >= mergeTries || !strings.Contains(strings.ToLower(err.Error()), "try again later") {
			return err
		}
		time.Sleep(wait)
		wait = min(wait*2, 2*time.Second)
	}
}

// How often, and how soon, MergePR asks again while the forge is still
// checking a pull request: about 15 seconds in all.
var (
	mergeTries     = 10
	mergeRetryWait = 250 * time.Millisecond
)

// CurrentUser returns the account the token belongs to.
func (c *Client) CurrentUser() (*User, error) {
	var u User
	if err := c.do(http.MethodGet, "/user", nil, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

// MyPull is a pull request the token's account opened: one SUBMIT.
type MyPull struct {
	Number      int       `json:"number"`
	Title       string    `json:"title"`
	URL         string    `json:"html_url"`
	State       string    `json:"state"`
	Created     time.Time `json:"created_at"`
	PullRequest *struct {
		Merged bool `json:"merged"`
	} `json:"pull_request"`
	Repository struct {
		Name string `json:"name"`
	} `json:"repository"`
}

// MyPulls returns the pull requests the token's account opened since a
// time, open or closed, newest first; owner, when set, keeps to one
// organization's repositories.
func (c *Client) MyPulls(owner string, since time.Time) ([]MyPull, error) {
	const limit = 50
	q := url.Values{
		"type":    {"pulls"},
		"created": {"true"},
		"state":   {"all"},
		"limit":   {strconv.Itoa(limit)},
		// since filters on the last update, which is never before creation
		"since": {since.UTC().Format(time.RFC3339)},
	}
	if owner != "" {
		q.Set("owner", owner)
	}
	var all []MyPull
	for page := 1; page <= 20; page++ {
		q.Set("page", strconv.Itoa(page))
		var batch []MyPull
		if err := c.do(http.MethodGet, "/repos/issues/search?"+q.Encode(), nil, &batch); err != nil {
			return nil, err
		}
		for _, p := range batch {
			if !p.Created.Before(since) {
				all = append(all, p)
			}
		}
		if len(batch) < limit {
			break
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Created.After(all[j].Created) })
	return all, nil
}

// Repo is one game on the forge.
type Repo struct {
	Name        string `json:"name"`
	FullName    string `json:"full_name"`
	Description string `json:"description"`
	CloneURL    string `json:"clone_url"`
	Empty       bool   `json:"empty"`
	Archived    bool   `json:"archived"`
	Updated     string `json:"updated_at"`
}

// GetRepo looks up one repository. The forge answers for a renamed one
// under its old name too, sending it as it is now.
func (c *Client) GetRepo(owner, repo string) (*Repo, error) {
	var r Repo
	if err := c.do(http.MethodGet, repoPath(owner, repo), nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// GetFile reads a file from a branch: its bytes and the blob SHA that
// ChangeFiles needs to replace it. A missing file is (nil, "", nil).
func (c *Client) GetFile(owner, repo, path, ref string) ([]byte, string, error) {
	var f struct {
		Type     string `json:"type"`
		Encoding string `json:"encoding"`
		Content  string `json:"content"`
		SHA      string `json:"sha"`
	}
	p := repoPath(owner, repo) + "/contents/" + escapePath(path) + "?ref=" + url.QueryEscape(ref)
	_, err := c.send(http.MethodGet, p, nil, &f)
	var nf *notFound
	if errors.As(err, &nf) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	if f.Type != "file" || f.Encoding != "base64" {
		return nil, "", fmt.Errorf("%s is not a file", path)
	}
	b, err := base64.StdEncoding.DecodeString(f.Content)
	if err != nil {
		return nil, "", fmt.Errorf("reading %s: %v", path, err)
	}
	return b, f.SHA, nil
}

// FileChange replaces one file's content; SHA is the blob it replaces.
type FileChange struct {
	Path    string
	Content []byte
	SHA     string
}

// ChangeFiles commits new contents for files straight onto a branch, as
// the token's owner.
func (c *Client) ChangeFiles(owner, repo, branch, message string, files []FileChange) error {
	list := make([]map[string]string, len(files))
	for i, f := range files {
		list[i] = map[string]string{
			"operation": "update",
			"path":      f.Path,
			"content":   base64.StdEncoding.EncodeToString(f.Content),
			"sha":       f.SHA,
		}
	}
	return c.do(http.MethodPost, repoPath(owner, repo)+"/contents", map[string]any{
		"branch":  branch,
		"message": message,
		"files":   list,
	}, nil)
}

// escapePath escapes each part of a path in a repository.
func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	return strings.Join(parts, "/")
}

// ListOrgRepos returns every repository in an organization the token can see.
func (c *Client) ListOrgRepos(org string) ([]Repo, error) {
	const limit = 50
	var all []Repo
	for page := 1; page <= 20; page++ {
		var batch []Repo
		path := fmt.Sprintf("/orgs/%s/repos?limit=%d&page=%d", url.PathEscape(org), limit, page)
		if err := c.do(http.MethodGet, path, nil, &batch); err != nil {
			return nil, err
		}
		all = append(all, batch...)
		if len(batch) < limit {
			break
		}
	}
	return all, nil
}

// CreateOrgRepo makes a new private repository in an organization, with a
// first commit on main so it can be cloned and pushed to straight away.
func (c *Client) CreateOrgRepo(org, name, description string) (*Repo, error) {
	var r Repo
	err := c.do(http.MethodPost, "/orgs/"+url.PathEscape(org)+"/repos", map[string]any{
		"name":           name,
		"description":    description,
		"private":        true,
		"auto_init":      true,
		"default_branch": "main",
		"readme":         "Default",
	}, &r)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// ListIssues returns the open and closed issues (pull requests excluded),
// paging through up to 20 pages of 50.
func (c *Client) ListIssues(owner, repo string) ([]Issue, error) {
	const limit = 50
	var all []Issue
	for page := 1; page <= 20; page++ {
		var batch []Issue
		path := fmt.Sprintf("%s/issues?state=all&type=issues&limit=%d&page=%d", repoPath(owner, repo), limit, page)
		if err := c.do(http.MethodGet, path, nil, &batch); err != nil {
			return nil, err
		}
		all = append(all, batch...)
		if len(batch) < limit {
			break
		}
	}
	return all, nil
}

// GetIssue returns one issue.
func (c *Client) GetIssue(owner, repo string, index int) (*Issue, error) {
	var issue Issue
	if err := c.do(http.MethodGet, fmt.Sprintf("%s/issues/%d", repoPath(owner, repo), index), nil, &issue); err != nil {
		return nil, err
	}
	return &issue, nil
}

// CreateIssue opens a new issue.
func (c *Client) CreateIssue(owner, repo, title, body string) (*Issue, error) {
	var issue Issue
	err := c.do(http.MethodPost, repoPath(owner, repo)+"/issues", map[string]any{
		"title": title,
		"body":  body,
	}, &issue)
	if err != nil {
		return nil, err
	}
	return &issue, nil
}

// EditIssue patches an issue (assignees, state, title, ...).
func (c *Client) EditIssue(owner, repo string, index int, patch map[string]any) (*Issue, error) {
	var issue Issue
	if err := c.do(http.MethodPatch, fmt.Sprintf("%s/issues/%d", repoPath(owner, repo), index), patch, &issue); err != nil {
		return nil, err
	}
	return &issue, nil
}

// IssueComment is one comment on an issue.
type IssueComment struct {
	ID       int64  `json:"id"`
	Body     string `json:"body"`
	User     *User  `json:"user"`
	IssueURL string `json:"issue_url"`
}

// Issue is the number of the issue this comment belongs to, read from the
// end of IssueURL (".../issues/12"), or 0 when it cannot be read.
func (c IssueComment) Issue() int {
	i := strings.LastIndex(c.IssueURL, "/issues/")
	if i < 0 {
		return 0
	}
	n, err := strconv.Atoi(c.IssueURL[i+len("/issues/"):])
	if err != nil {
		return 0
	}
	return n
}

// commentsHardCap bounds how many pages ListRepoComments walks when the forge
// does not say how many comments there are.
const commentsHardCap = 200

// ListRepoComments returns the newest comments on the repo's issues, at most
// maxPages*50 of them, sorted by ID ascending (oldest first).
//
// Forgejo lists repo comments oldest first and has no sort parameter, so
// reading the first maxPages pages would drop the newest comments on a busy
// repo. Instead the first page is read along with X-Total-Count, which says
// where the last page is; then only the last pages are read (one extra when
// the last page is partial, so a full maxPages*50 can be returned). If the
// forge does not send X-Total-Count, every page is read up to
// commentsHardCap pages and the newest are kept. Comments are de-duplicated
// by ID, since one posted between requests shifts the pages.
func (c *Client) ListRepoComments(owner, repo string, maxPages int) ([]IssueComment, error) {
	const limit = 50
	if maxPages < 1 {
		return nil, nil
	}
	base := repoPath(owner, repo) + "/issues/comments"
	fetch := func(page int) ([]IssueComment, http.Header, error) {
		var batch []IssueComment
		h, err := c.doHeader(http.MethodGet, fmt.Sprintf("%s?limit=%d&page=%d", base, limit, page), nil, &batch)
		return batch, h, err
	}

	first, h, err := fetch(1)
	if err != nil {
		return nil, err
	}
	all := first
	if len(first) == limit {
		total, terr := strconv.Atoi(h.Get("X-Total-Count"))
		if terr == nil && total >= 0 {
			last := (total + limit - 1) / limit
			start := last - maxPages // one extra page covers a partial last page
			if start < 2 {
				start = 2
			} else {
				all = nil // page 1 is older than everything wanted
			}
			for page := start; page <= last; page++ {
				batch, _, err := fetch(page)
				if err != nil {
					return nil, err
				}
				all = append(all, batch...)
			}
		} else {
			for page := 2; page <= commentsHardCap; page++ {
				batch, _, err := fetch(page)
				if err != nil {
					return nil, err
				}
				all = append(all, batch...)
				if len(batch) < limit {
					break
				}
			}
		}
	}

	sort.SliceStable(all, func(i, j int) bool { return all[i].ID < all[j].ID })
	out := all[:0]
	for i, cm := range all {
		if i > 0 && cm.ID == all[i-1].ID {
			continue
		}
		out = append(out, cm)
	}
	if max := maxPages * limit; len(out) > max {
		out = out[len(out)-max:]
	}
	return out, nil
}

// CommentIssue adds a comment to an issue.
func (c *Client) CommentIssue(owner, repo string, index int, body string) error {
	return c.do(http.MethodPost, fmt.Sprintf("%s/issues/%d/comments", repoPath(owner, repo), index), map[string]any{
		"body": body,
	}, nil)
}

func (c *Client) do(method, path string, in, out any) error {
	_, err := c.doHeader(method, path, in, out)
	return err
}

// doHeader is do, also returning the response headers.
func (c *Client) doHeader(method, path string, in, out any) (http.Header, error) {
	h, err := c.send(method, path, in, out)
	var se *scopeError
	if Refresh == nil || !errors.As(err, &se) {
		return h, err
	}
	token, rerr := Refresh(c.Token)
	if rerr != nil {
		return nil, fmt.Errorf("%v (and getting new access from the server failed: %v)", err, rerr)
	}
	c.Token = token
	return c.send(method, path, in, out)
}

// notFound is the forge answering 404.
type notFound struct{ msg string }

func (e *notFound) Error() string { return e.msg }

// scopeError is the forge refusing a token that lacks a scope.
type scopeError struct{ msg string }

func (e *scopeError) Error() string { return e.msg }

// send makes one request. A 2xx response with an empty body is success even
// when out is set (out is then left as it was).
func (c *Client) send(method, path string, in, out any) (http.Header, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}

	req, err := http.NewRequest(method, c.BaseURL+"/api/v1"+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "token "+c.Token)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		var e struct {
			Message string `json:"message"`
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = json.Unmarshal(b, &e)
		if e.Message == "" {
			e.Message = strings.TrimSpace(string(b))
		}
		if e.Message == "" {
			e.Message = resp.Status
		}
		if resp.StatusCode == http.StatusForbidden && strings.Contains(e.Message, "required scope") {
			return nil, &scopeError{e.Message}
		}
		if resp.StatusCode == http.StatusNotFound {
			return nil, &notFound{e.Message}
		}
		return nil, fmt.Errorf("%s", e.Message)
	}

	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil && err != io.EOF {
			return nil, err
		}
	}
	return resp.Header, nil
}
