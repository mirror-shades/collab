// Package join handles the one-time onboarding call to the server.
package join

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Response is what the server returns after a successful join.
type Response struct {
	User     string `json:"user"`
	Token    string `json:"token"`
	ForgeURL string `json:"forge_url"`
	Org      string `json:"org"`                // where every game lives
	RepoURL  string `json:"repo_url,omitempty"` // older servers: the one game
}

// ParseInvite accepts either a bare invite code or a full join link such
// as https://git.example.com/join/abc123 and returns the server and code.
func ParseInvite(arg, fallbackServer string) (server, code string, err error) {
	if strings.Contains(arg, "://") {
		u, parseErr := url.Parse(arg)
		if parseErr != nil {
			return "", "", parseErr
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) == 0 || parts[len(parts)-1] == "" {
			return "", "", fmt.Errorf("the link has no invite code")
		}
		return u.Scheme + "://" + u.Host, parts[len(parts)-1], nil
	}
	if fallbackServer == "" {
		return "", "", fmt.Errorf("server URL is required for a bare invite code")
	}
	return strings.TrimRight(fallbackServer, "/"), arg, nil
}

// Join exchanges an invite code for a user, token and the organization
// that holds the games.
func Join(serverURL, invite, name string) (*Response, error) {
	return post(serverURL, "/api/join", map[string]string{"invite": invite, "name": name})
}

// Refresh swaps a token from an earlier join for one with the scopes the
// app needs now.
func Refresh(serverURL, user, token string) (*Response, error) {
	return post(serverURL, "/api/refresh", map[string]string{"user": user, "token": token})
}

func post(serverURL, path string, in map[string]string) (*Response, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Post(strings.TrimRight(serverURL, "/")+path, "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusNotFound {
			return nil, fmt.Errorf("the server is out of date: ask whoever runs it to update it")
		}
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		return nil, fmt.Errorf("%s", e.Error)
	}

	var out Response
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	if out.Token == "" || out.ForgeURL == "" || (out.Org == "" && out.RepoURL == "") {
		return nil, fmt.Errorf("server sent an incomplete response")
	}
	return &out, nil
}
