// Package studio talks to collab-server about games: renaming, describing
// and archiving them, which members cannot do on the forge themselves.
package studio

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"collab/internal/join"
)

// Edit is what to change about a game; nil fields stay as they are.
type Edit struct {
	Name        *string `json:"name,omitempty"` // the repository's new name
	Description *string `json:"description,omitempty"`
	Archived    *bool   `json:"archived,omitempty"`
}

// Repo is a game's repository after a change.
type Repo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	CloneURL    string `json:"clone_url"`
	Archived    bool   `json:"archived"`
}

// HTTP is the client used for requests; tests may replace it.
var HTTP = &http.Client{Timeout: 30 * time.Second}

// EditGame changes the game whose repository is repo, signed in with the
// member's forge token.
func EditGame(server, token, repo string, e Edit) (*Repo, error) {
	u, err := url.Parse(server)
	if err != nil {
		return nil, fmt.Errorf("invalid server URL %q: %v", server, err)
	}
	if err := join.CheckSecure(u, "server URL"); err != nil {
		return nil, err
	}
	if token == "" {
		return nil, fmt.Errorf("join the studio server first")
	}
	body, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodPatch,
		strings.TrimRight(server, "/")+"/api/games/"+url.PathEscape(repo), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "token "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach the studio server: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var out struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&out)
		switch {
		case out.Error != "":
			if resp.StatusCode == http.StatusUnauthorized {
				return nil, fmt.Errorf("the studio server didn't accept your sign-in; reopen collab so it can refresh it")
			}
			return nil, fmt.Errorf("%s", out.Error)
		case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed:
			// an older deploy hands /api/games/ on to the forge
			return nil, join.ErrOldServer
		default:
			return nil, fmt.Errorf("the studio server answered %s", resp.Status)
		}
	}
	var out Repo
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	if out.Name == "" || out.CloneURL == "" {
		return nil, fmt.Errorf("the studio server sent an incomplete answer")
	}
	return &out, nil
}
