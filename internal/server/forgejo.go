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
	"log"
	"net/http"
	"net/url"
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

// SetAvatar uploads the account's picture, signing in as the user with the
// password CreateUser made (so it must come before CreateToken).
func (f *Forgejo) SetAvatar(ctx context.Context, username string, png []byte) error {
	f.mu.Lock()
	pw := f.passwords[username]
	f.mu.Unlock()
	if pw == "" {
		return fmt.Errorf("no password for %s", username)
	}
	return f.requestBasic(ctx, http.MethodPost, "/api/v1/user/avatar", username, pw, map[string]string{
		"image": base64.StdEncoding.EncodeToString(png),
	}, nil)
}

// tokenScopes are what the app needs: repositories and issues for the
// games, organization to list and create them, user to know who "me" is
// on the board.
var tokenScopes = []string{"write:repository", "write:issue", "write:organization", "read:user"}

// CreateToken issues a personal access token for a friend.
func (f *Forgejo) CreateToken(ctx context.Context, username string) (string, error) {
	f.mu.Lock()
	pw := f.passwords[username]
	f.mu.Unlock()
	if pw == "" {
		return "", fmt.Errorf("no password for %s", username)
	}

	token, err := f.mintToken(ctx, username, pw, "collab-launcher")
	if err != nil {
		return "", err
	}

	f.mu.Lock()
	delete(f.passwords, username)
	f.mu.Unlock()
	return token, nil
}

// RefreshToken swaps a member's token for a new one with tokenScopes,
// once it has shown that token really is theirs, and deletes the old one.
func (f *Forgejo) RefreshToken(ctx context.Context, username, token string) (string, error) {
	// The token itself must be live. A token with read:user says who owns
	// it; an older one without that scope is refused with 403, not 401.
	var me struct {
		Login string `json:"login"`
	}
	err := f.request(ctx, http.MethodGet, "/api/v1/user", "token "+token, nil, &me)
	switch {
	case err == nil:
		if !strings.EqualFold(me.Login, username) {
			return "", ErrBadToken
		}
	case isStatus(err, http.StatusForbidden):
		// valid, but it cannot say whose: the token list below must
	default:
		if isStatus(err, http.StatusUnauthorized) {
			return "", ErrBadToken
		}
		return "", err
	}

	// The server forgot the member's password after joining (they never
	// use it), so set a fresh one to act as them.
	pw, err := randomPassword()
	if err != nil {
		return "", err
	}
	err = f.request(ctx, http.MethodPatch, "/api/v1/admin/users/"+username, "token "+f.AdminToken, map[string]any{
		"login_name":           username,
		"source_id":            0,
		"password":             pw,
		"must_change_password": false,
	}, nil)
	if err != nil {
		if isStatus(err, http.StatusNotFound) {
			return "", ErrBadToken
		}
		return "", fmt.Errorf("could not reset the password: %v", err)
	}

	var tokens []struct {
		ID        int64  `json:"id"`
		LastEight string `json:"token_last_eight"`
	}
	path := "/api/v1/users/" + username + "/tokens"
	if err := f.requestBasic(ctx, http.MethodGet, path, username, pw, nil, &tokens); err != nil {
		return "", fmt.Errorf("could not list tokens: %v", err)
	}
	var oldID int64
	for _, t := range tokens {
		if len(token) >= 8 && t.LastEight != "" && t.LastEight == token[len(token)-8:] {
			oldID = t.ID
		}
	}
	if oldID == 0 {
		// A live token that is not on this user's list is someone else's.
		return "", ErrBadToken
	}

	name := fmt.Sprintf("collab-launcher-%d", time.Now().Unix())
	fresh, err := f.mintToken(ctx, username, pw, name)
	if err != nil {
		return "", err
	}
	if err := f.requestBasic(ctx, http.MethodDelete, fmt.Sprintf("%s/%d", path, oldID), username, pw, nil, nil); err != nil {
		// the new token works either way; the old one just lingers
		log.Printf("refresh: could not delete the old token of %q: %v", username, err)
	}
	return fresh, nil
}

// Member says which member owns token: a live token whose user is in the
// members team. Anyone else, the forge's own admin included, is refused.
func (f *Forgejo) Member(ctx context.Context, token string) (string, error) {
	var me struct {
		Login string `json:"login"`
	}
	err := f.request(ctx, http.MethodGet, "/api/v1/user", "token "+token, nil, &me)
	if isStatus(err, http.StatusUnauthorized) || isStatus(err, http.StatusForbidden) {
		// 403: a token from before read:user; the app refreshes those
		return "", ErrBadToken
	}
	if err != nil {
		return "", err
	}
	if me.Login == "" {
		return "", ErrBadToken
	}

	f.mu.Lock()
	id := f.teamID
	f.mu.Unlock()
	if id == 0 {
		if err := f.EnsureOrg(ctx); err != nil {
			return "", err
		}
		f.mu.Lock()
		id = f.teamID
		f.mu.Unlock()
	}
	err = f.request(ctx, http.MethodGet, fmt.Sprintf("/api/v1/teams/%d/members/%s", id, me.Login),
		"token "+f.AdminToken, nil, nil)
	if isStatus(err, http.StatusNotFound) {
		return "", ErrBadToken
	}
	if err != nil {
		return "", err
	}
	return me.Login, nil
}

// EditGame changes a game's repository in the organization.
func (f *Forgejo) EditGame(ctx context.Context, repo string, e GameEdit) (*GameRepo, error) {
	var out GameRepo
	path := "/api/v1/repos/" + url.PathEscape(f.Org) + "/" + url.PathEscape(repo)
	err := f.request(ctx, http.MethodPatch, path, "token "+f.AdminToken, e, &out)
	switch {
	case isStatus(err, http.StatusNotFound):
		return nil, ErrNoGame
	case e.Name != nil && (isStatus(err, http.StatusConflict) || isStatus(err, http.StatusUnprocessableEntity)):
		// Forgejo says 422 "repository with the same name already exists"
		return nil, ErrGameExists
	case err != nil:
		return nil, err
	}
	return &out, nil
}

// mintToken creates a token called name, signing in as the user.
func (f *Forgejo) mintToken(ctx context.Context, username, pw, name string) (string, error) {
	var out struct {
		Token string `json:"token"`
		SHA1  string `json:"sha1"`
	}
	path := "/api/v1/users/" + username + "/tokens"
	body := map[string]any{"name": name, "scopes": tokenScopes}

	err := f.requestBasic(ctx, http.MethodPost, path, username, pw, body, &out)
	if scopesRejected(err) {
		// Older forges only understand the "all" scope. Only fall back when
		// the forge turned the scopes down: "all" grants far more, so a
		// network blip, a 5xx or an auth failure must not lead to it.
		body["scopes"] = []string{"all"}
		if err2 := f.requestBasic(ctx, http.MethodPost, path, username, pw, body, &out); err2 != nil {
			return "", err
		}
	} else if err != nil {
		return "", err
	}

	token := out.Token
	if token == "" {
		token = out.SHA1
	}
	if token == "" {
		return "", fmt.Errorf("forge returned an empty token")
	}
	return token, nil
}

// scopesRejected reports whether a token request failed because the forge
// does not understand the scopes it was given (400 or 422), as opposed to
// failing for any other reason.
func scopesRejected(err error) bool {
	return isStatus(err, http.StatusBadRequest) || isStatus(err, http.StatusUnprocessableEntity)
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
