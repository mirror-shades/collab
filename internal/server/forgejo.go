package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// TeamName is the team every member joins. It can write to every
// repository in the organization and create new ones.
const TeamName = "members"

// Forgejo talks to a Forgejo/Gitea instance with an admin token.
type Forgejo struct {
	BaseURL    string
	AdminToken string
	Org        string // organization that holds the games
	HTTP       *http.Client

	mu        sync.Mutex
	passwords map[string]string
	teamID    int64
}

// NewForgejo builds a forge client for the games in org.
func NewForgejo(baseURL, adminToken, org string) *Forgejo {
	return &Forgejo{
		BaseURL:    strings.TrimRight(baseURL, "/"),
		AdminToken: adminToken,
		Org:        org,
		HTTP:       &http.Client{Timeout: 30 * time.Second},
		passwords:  map[string]string{},
	}
}

// EnsureOrg creates the organization and its members team when missing,
// and remembers the team.
func (f *Forgejo) EnsureOrg(ctx context.Context) error {
	auth := "token " + f.AdminToken
	err := f.request(ctx, http.MethodGet, "/api/v1/orgs/"+f.Org, auth, nil, nil)
	if isStatus(err, http.StatusNotFound) {
		err = f.request(ctx, http.MethodPost, "/api/v1/orgs", auth, map[string]any{
			"username":   f.Org,
			"full_name":  f.Org,
			"visibility": "private",
		}, nil)
	}
	if err != nil {
		return fmt.Errorf("organization %s: %v", f.Org, err)
	}

	var teams []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	if err := f.request(ctx, http.MethodGet, "/api/v1/orgs/"+f.Org+"/teams?limit=50", auth, nil, &teams); err != nil {
		return fmt.Errorf("teams of %s: %v", f.Org, err)
	}
	for _, t := range teams {
		if strings.EqualFold(t.Name, TeamName) {
			f.mu.Lock()
			f.teamID = t.ID
			f.mu.Unlock()
			return nil
		}
	}

	units := []string{"repo.code", "repo.issues", "repo.pulls", "repo.releases", "repo.wiki"}
	unitsMap := map[string]string{}
	for _, u := range units {
		unitsMap[u] = "write"
	}
	var team struct {
		ID int64 `json:"id"`
	}
	err = f.request(ctx, http.MethodPost, "/api/v1/orgs/"+f.Org+"/teams", auth, map[string]any{
		"name":                      TeamName,
		"description":               "Everyone who joined with an invite",
		"permission":                "write",
		"includes_all_repositories": true,
		"can_create_org_repo":       true,
		"units":                     units,
		"units_map":                 unitsMap,
	}, &team)
	if err != nil {
		return fmt.Errorf("creating the %s team: %v", TeamName, err)
	}
	f.mu.Lock()
	f.teamID = team.ID
	f.mu.Unlock()
	return nil
}

// AddMember puts a user in the members team.
func (f *Forgejo) AddMember(ctx context.Context, username string) error {
	f.mu.Lock()
	id := f.teamID
	f.mu.Unlock()
	if id == 0 {
		if err := f.EnsureOrg(ctx); err != nil {
			return err
		}
		f.mu.Lock()
		id = f.teamID
		f.mu.Unlock()
	}
	return f.request(ctx, http.MethodPut, fmt.Sprintf("/api/v1/teams/%d/members/%s", id, username),
		"token "+f.AdminToken, nil, nil)
}

type apiError struct {
	Status  int
	Message string
}

func (e *apiError) Error() string { return e.Message }

func isStatus(err error, code int) bool {
	var e *apiError
	return errors.As(err, &e) && e.Status == code
}

// CreateUser makes a forge account for a friend.
func (f *Forgejo) CreateUser(ctx context.Context, username, displayName string) error {
	pw, err := randomPassword()
	if err != nil {
		return err
	}

	err = f.request(ctx, http.MethodPost, "/api/v1/admin/users", "token "+f.AdminToken, map[string]any{
		"username":             username,
		"full_name":            displayName,
		"email":                username + "@collab.local",
		"password":             pw,
		"must_change_password": false,
	}, nil)
	if err != nil {
		if isStatus(err, http.StatusConflict) || isStatus(err, http.StatusUnprocessableEntity) {
			return ErrNameTaken
		}
		return err
	}

	f.mu.Lock()
	f.passwords[username] = pw
	f.mu.Unlock()
	return nil
}

// CreateToken issues a personal access token for a friend.
func (f *Forgejo) CreateToken(ctx context.Context, username string) (string, error) {
	f.mu.Lock()
	pw := f.passwords[username]
	f.mu.Unlock()
	if pw == "" {
		return "", fmt.Errorf("no password for %s", username)
	}

	var out struct {
		Token string `json:"token"`
		SHA1  string `json:"sha1"`
	}
	path := "/api/v1/users/" + username + "/tokens"
	// repositories and issues for the games, organization to list and create
	// them, user to know who "me" is on the board
	body := map[string]any{"name": "collab-launcher", "scopes": []string{
		"write:repository", "write:issue", "write:organization", "read:user",
	}}

	err := f.requestBasic(ctx, http.MethodPost, path, username, pw, body, &out)
	if err != nil {
		// Older forges only understand the "all" scope.
		body["scopes"] = []string{"all"}
		if err2 := f.requestBasic(ctx, http.MethodPost, path, username, pw, body, &out); err2 != nil {
			return "", err
		}
	}

	token := out.Token
	if token == "" {
		token = out.SHA1
	}
	if token == "" {
		return "", fmt.Errorf("forge returned an empty token")
	}

	f.mu.Lock()
	delete(f.passwords, username)
	f.mu.Unlock()
	return token, nil
}

func (f *Forgejo) requestBasic(ctx context.Context, method, path, user, pass string, in, out any) error {
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
	return f.request(ctx, method, path, auth, in, out)
}

func (f *Forgejo) request(ctx context.Context, method, path, auth string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, f.BaseURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := f.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		msg := strings.TrimSpace(string(b))
		var e struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(b, &e) == nil && e.Message != "" {
			msg = e.Message
		}
		if msg == "" {
			msg = resp.Status
		}
		return &apiError{Status: resp.StatusCode, Message: msg}
	}

	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

func randomPassword() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
