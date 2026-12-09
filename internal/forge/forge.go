// Package forge is a minimal Forgejo/Gitea API client: enough to open a
// pull request and merge it.
package forge

import (
	"bytes"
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

// CreatePR opens a pull request from head into base.
func (c *Client) CreatePR(owner, repo, title, head, base, body string) (*PullRequest, error) {
	var pr PullRequest
	err := c.do(http.MethodPost, fmt.Sprintf("/repos/%s/%s/pulls", owner, repo), map[string]any{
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
		path := fmt.Sprintf("/repos/%s/%s/pulls?state=open&limit=50&page=%d", owner, repo, page)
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
func (c *Client) MergePR(owner, repo string, index int) error {
	var res struct {
		Merged  bool   `json:"merged"`
		Message string `json:"message"`
	}
	err := c.do(http.MethodPost, fmt.Sprintf("/repos/%s/%s/pulls/%d/merge", owner, repo, index), map[string]any{
		"Do": "merge",
	}, &res)
	if err != nil {
		return err
	}
	if !res.Merged {
		if res.Message == "" {
			res.Message = "the forge did not merge the change"
		}
		return fmt.Errorf("%s", res.Message)
	}
	return nil
}

// CurrentUser returns the account the token belongs to.
func (c *Client) CurrentUser() (*User, error) {
	var u User
	if err := c.do(http.MethodGet, "/user", nil, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

// Repo is one game on the forge.
type Repo struct {
	Name        string `json:"name"`
	FullName    string `json:"full_name"`
	Description string `json:"description"`
	CloneURL    string `json:"clone_url"`
	Empty       bool   `json:"empty"`
	Updated     string `json:"updated_at"`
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

// ListIssues returns the open and closed issues (pull requests excluded).
func (c *Client) ListIssues(owner, repo string) ([]Issue, error) {
	var out []Issue
	err := c.do(http.MethodGet, fmt.Sprintf("/repos/%s/%s/issues?state=all&type=issues&limit=50", owner, repo), nil, &out)
	return out, err
}

// GetIssue returns one issue.
func (c *Client) GetIssue(owner, repo string, index int) (*Issue, error) {
	var issue Issue
	if err := c.do(http.MethodGet, fmt.Sprintf("/repos/%s/%s/issues/%d", owner, repo, index), nil, &issue); err != nil {
		return nil, err
	}
	return &issue, nil
}

// CreateIssue opens a new issue.
func (c *Client) CreateIssue(owner, repo, title, body string) (*Issue, error) {
	var issue Issue
	err := c.do(http.MethodPost, fmt.Sprintf("/repos/%s/%s/issues", owner, repo), map[string]any{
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
	if err := c.do(http.MethodPatch, fmt.Sprintf("/repos/%s/%s/issues/%d", owner, repo, index), patch, &issue); err != nil {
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

// ListRepoComments returns the comments on every issue in the repo, oldest
// first, stopping after maxPages pages of 50.
func (c *Client) ListRepoComments(owner, repo string, maxPages int) ([]IssueComment, error) {
	const limit = 50
	var all []IssueComment
	for page := 1; page <= maxPages; page++ {
		var batch []IssueComment
		path := fmt.Sprintf("/repos/%s/%s/issues/comments?limit=%d&page=%d", owner, repo, limit, page)
		if err := c.do(http.MethodGet, path, nil, &batch); err != nil {
			return nil, err
		}
		all = append(all, batch...)
		if len(batch) < limit {
			break
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].ID < all[j].ID })
	return all, nil
}

// CommentIssue adds a comment to an issue.
func (c *Client) CommentIssue(owner, repo string, index int, body string) error {
	return c.do(http.MethodPost, fmt.Sprintf("/repos/%s/%s/issues/%d/comments", owner, repo, index), map[string]any{
		"body": body,
	}, nil)
}

func (c *Client) do(method, path string, in, out any) error {
	err := c.send(method, path, in, out)
	var se *scopeError
	if Refresh == nil || !errors.As(err, &se) {
		return err
	}
	token, rerr := Refresh(c.Token)
	if rerr != nil {
		return fmt.Errorf("%v (and getting new access from the server failed: %v)", err, rerr)
	}
	c.Token = token
	return c.send(method, path, in, out)
}

// scopeError is the forge refusing a token that lacks a scope.
type scopeError struct{ msg string }

func (e *scopeError) Error() string { return e.msg }

func (c *Client) send(method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}

	req, err := http.NewRequest(method, c.BaseURL+"/api/v1"+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "token "+c.Token)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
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
			return &scopeError{e.Message}
		}
		return fmt.Errorf("%s", e.Message)
	}

	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}
