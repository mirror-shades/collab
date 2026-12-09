// Package join handles the one-time onboarding call to the server.
package join

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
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
		if err := checkSecure(u, "invite link"); err != nil {
			return "", "", err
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

// ErrOldServer means the server doesn't have the endpoint asked for: it
// predates it.
var ErrOldServer = errors.New("the server is out of date: ask whoever runs it to update it")

// Check asks whether invite would be accepted, without using it up. A nil
// error means it would; ErrOldServer means this server can't say.
func Check(serverURL, invite string) error {
	resp, err := send(serverURL, "/api/check", map[string]string{"invite": invite})
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

func post(serverURL, path string, in map[string]string) (*Response, error) {
	resp, err := send(serverURL, path, in)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var out Response
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	if out.Token == "" || out.ForgeURL == "" || (out.Org == "" && out.RepoURL == "") {
		return nil, fmt.Errorf("server sent an incomplete response")
	}
	fu, err := url.Parse(out.ForgeURL)
	if err != nil || fu.Host == "" {
		return nil, fmt.Errorf("server sent an invalid forge URL %q", out.ForgeURL)
	}
	if err := checkSecure(fu, "forge URL from the server"); err != nil {
		return nil, err
	}
	// the user and token later go, one per line, to `git credential approve`
	if strings.ContainsAny(out.Token, "\r\n") || strings.ContainsAny(out.User, "\r\n") {
		return nil, fmt.Errorf("server sent a user or token with a line break")
	}
	return &out, nil
}

// send posts in as JSON and returns the 200 response, whose body the caller
// closes; any other status becomes the server's error.
func send(serverURL, path string, in map[string]string) (*http.Response, error) {
	su, err := url.Parse(serverURL)
	if err != nil {
		return nil, fmt.Errorf("invalid server URL %q: %v", serverURL, err)
	}
	if err := checkSecure(su, "server URL"); err != nil {
		return nil, err
	}
	body, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Post(strings.TrimRight(serverURL, "/")+path, "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		// an older deploy sends unknown /api paths on to the forge, which
		// answers 404 or 405
		if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
			return nil, ErrOldServer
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
	return resp, nil
}

// checkSecure refuses a URL the token would travel over in the clear: it
// must be https, except on this computer (localhost, 127.0.0.1, ::1), where
// tests and local servers run plain http.
func checkSecure(u *url.URL, what string) error {
	if u.Host == "" {
		return fmt.Errorf("the %s %q has no host", what, u.String())
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return nil
	case "http":
		if isLoopback(u.Hostname()) {
			return nil
		}
		return fmt.Errorf("the %s %q is not https: refusing to send a login over plain http", what, u.String())
	default:
		return fmt.Errorf("the %s %q is not an https URL", what, u.String())
	}
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// CheckSecure refuses a URL that would send a token over plain http to
// anything but this machine.
func CheckSecure(u *url.URL, what string) error { return checkSecure(u, what) }
