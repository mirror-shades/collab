// Package forge is a minimal Forgejo/Gitea API client: enough to open a
// pull request and merge it.
package forge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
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
}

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

func (c *Client) do(method, path string, in, out any) error {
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
		return fmt.Errorf("%s", e.Message)
	}

	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}
