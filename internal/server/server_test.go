package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeForge struct {
	created   []string
	members   []string
	names     map[string]string // username -> display name
	avatars   map[string][]byte
	failName  bool // every username is taken
	failToken bool
}

func (f *fakeForge) CreateUser(ctx context.Context, username, displayName string) error {
	if f.failName || f.names[username] != "" {
		return ErrNameTaken
	}
	if f.names == nil {
		f.names = map[string]string{}
	}
	f.names[username] = displayName
	f.created = append(f.created, username)
	return nil
}

func (f *fakeForge) SetAvatar(ctx context.Context, username string, png []byte) error {
	if f.avatars == nil {
		f.avatars = map[string][]byte{}
	}
	f.avatars[username] = png
	return nil
}

func (f *fakeForge) AddMember(ctx context.Context, username string) error {
	f.members = append(f.members, username)
	return nil
}

func (f *fakeForge) CreateToken(ctx context.Context, username string) (string, error) {
	if f.failToken {
		return "", errors.New("boom")
	}
	return "tok-" + username, nil
}

func (f *fakeForge) RefreshToken(ctx context.Context, username, token string) (string, error) {
	if token != "old-"+username {
		return "", ErrBadToken
	}
	return "new-" + username, nil
}

func TestRefresh(t *testing.T) {
	s, _, _ := newTestServer(t, nil)
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/refresh", strings.NewReader(body))
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		return rec
	}

	rec := post(`{"user":"sam","token":"old-sam"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	var resp map[string]string
	json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp["token"] != "new-sam" || resp["user"] != "sam" || resp["org"] != "studio" {
		t.Fatalf("resp = %v", resp)
	}

	if rec := post(`{"user":"sam","token":"old-kim"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("someone else's token: status = %d", rec.Code)
	}
	if rec := post(`{"user":"../admin","token":"old-sam"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("odd user name: status = %d", rec.Code)
	}
}

func newTestServer(t *testing.T, limiter *Limiter) (*Server, *InviteStore, *fakeForge) {
	t.Helper()
	invites, err := OpenInvites(filepath.Join(t.TempDir(), "invites.json"))
	if err != nil {
		t.Fatal(err)
	}
	ff := &fakeForge{}
	s := New(invites, ff, Config{
		PublicURL: "http://join.test",
		ForgeURL:  "http://forge.test",
		Org:       "studio",
	}, limiter)
	return s, invites, ff
}

func postJoin(t *testing.T, h http.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/join", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestJoinCreatesUser(t *testing.T) {
	s, invites, ff := newTestServer(t, nil)
	inv, err := invites.Create(time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	rec := postJoin(t, s.Handler(), `{"invite":"`+inv.Code+`","name":"Sam!"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}

	var resp map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp["user"] != "sam" || resp["token"] != "tok-sam" {
		t.Fatalf("response = %v", resp)
	}
	if resp["org"] != "studio" || resp["forge_url"] != "http://forge.test" {
		t.Fatalf("response = %v", resp)
	}

	// Invites are single use.
	if rec := postJoin(t, s.Handler(), `{"invite":"`+inv.Code+`","name":"Sam!"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("second use status = %d", rec.Code)
	}
	if len(ff.members) != 1 || ff.members[0] != "sam" {
		t.Fatalf("team members = %v", ff.members)
	}
}

func TestJoinBadInvite(t *testing.T) {
	s, _, _ := newTestServer(t, nil)
	if rec := postJoin(t, s.Handler(), `{"invite":"nope","name":"Sam"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestJoinMissingFields(t *testing.T) {
	s, _, _ := newTestServer(t, nil)
	if rec := postJoin(t, s.Handler(), `{"invite":"x"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", rec.Code)
	}
}

// Joining again with the same name makes a new account with its own
// avatar, shown under the same name.
func TestJoinSameNameMakesNewAccount(t *testing.T) {
	s, invites, ff := newTestServer(t, nil)
	var users []string
	for i := 0; i < 3; i++ {
		inv, err := invites.Create(time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		rec := postJoin(t, s.Handler(), `{"invite":"`+inv.Code+`","name":"Logan"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("join %d: status = %d, body %s", i, rec.Code, rec.Body)
		}
		var resp map[string]string
		json.Unmarshal(rec.Body.Bytes(), &resp)
		users = append(users, resp["user"])
	}
	if strings.Join(users, ",") != "logan,logan-2,logan-3" {
		t.Fatalf("users = %v", users)
	}
	for _, u := range users {
		if ff.names[u] != "Logan" || len(ff.avatars[u]) == 0 {
			t.Fatalf("%s: name %q, avatar %d bytes", u, ff.names[u], len(ff.avatars[u]))
		}
	}
	if string(ff.avatars["logan"]) == string(ff.avatars["logan-2"]) {
		t.Fatal("each account should get its own avatar")
	}
}

func TestJoinNoFreeNameKeepsInvite(t *testing.T) {
	s, invites, ff := newTestServer(t, nil)
	inv, err := invites.Create(time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	ff.failName = true
	if rec := postJoin(t, s.Handler(), `{"invite":"`+inv.Code+`","name":"Sam"}`); rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", rec.Code)
	}

	ff.failName = false
	if rec := postJoin(t, s.Handler(), `{"invite":"`+inv.Code+`","name":"Sam"}`); rec.Code != http.StatusOK {
		t.Fatalf("retry status = %d, body %s", rec.Code, rec.Body)
	}
}

func TestJoinTokenFailureKeepsInvite(t *testing.T) {
	s, invites, ff := newTestServer(t, nil)
	inv, err := invites.Create(time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	ff.failToken = true
	if rec := postJoin(t, s.Handler(), `{"invite":"`+inv.Code+`","name":"Sam"}`); rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", rec.Code)
	}

	ff.failToken = false
	if rec := postJoin(t, s.Handler(), `{"invite":"`+inv.Code+`","name":"Sam"}`); rec.Code != http.StatusOK {
		t.Fatalf("retry status = %d, body %s", rec.Code, rec.Body)
	}
}

func TestJoinRateLimited(t *testing.T) {
	s, _, _ := newTestServer(t, NewLimiter(1, time.Minute))
	if rec := postJoin(t, s.Handler(), `{"invite":"x","name":"Sam"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("first status = %d", rec.Code)
	}
	if rec := postJoin(t, s.Handler(), `{"invite":"x","name":"Sam"}`); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second status = %d", rec.Code)
	}
}

func TestInviteCreatedByAnotherProcess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "invites.json")

	// The running server opened the file first...
	running, err := OpenInvites(path)
	if err != nil {
		t.Fatal(err)
	}

	// ...then the CLI process created an invite.
	cli, err := OpenInvites(path)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := cli.Create(time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := running.Take(inv.Code); err != nil {
		t.Fatalf("running server did not see the new invite: %v", err)
	}
}

func TestInvitePersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "invites.json")

	first, err := OpenInvites(path)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := first.Create(time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	second, err := OpenInvites(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := second.Take(inv.Code); err != nil {
		t.Fatalf("take after reopen: %v", err)
	}

	third, err := OpenInvites(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := third.Take(inv.Code); !errors.Is(err, ErrInvalidInvite) {
		t.Fatalf("reuse after reopen = %v, want ErrInvalidInvite", err)
	}
}

func TestInviteExpiry(t *testing.T) {
	invites, err := OpenInvites(filepath.Join(t.TempDir(), "invites.json"))
	if err != nil {
		t.Fatal(err)
	}
	inv, err := invites.Create(-time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := invites.Take(inv.Code); !errors.Is(err, ErrInvalidInvite) {
		t.Fatalf("expired invite = %v, want ErrInvalidInvite", err)
	}
}

// A join takes an invite, the CLI makes another while the join is still
// running, then the join fails and releases its invite: the new one must
// survive.
func TestReleaseKeepsInviteCreatedMeanwhile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "invites.json")

	running, err := OpenInvites(path)
	if err != nil {
		t.Fatal(err)
	}
	first, err := running.Create(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := running.Take(first.Code); err != nil {
		t.Fatal(err)
	}

	// the CLI, a separate process, creates an invite mid-join
	cli, err := OpenInvites(path)
	if err != nil {
		t.Fatal(err)
	}
	second, err := cli.Create(time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	// the join fails
	running.Release(first.Code)

	check, err := OpenInvites(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := check.Take(second.Code); err != nil {
		t.Fatalf("invite created during the join was lost: %v", err)
	}
	if _, err := check.Take(first.Code); err != nil {
		t.Fatalf("released invite not usable again: %v", err)
	}
}

// Two processes creating invites must not overwrite each other's.
func TestCreateKeepsOtherProcessInvites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "invites.json")

	a, err := OpenInvites(path)
	if err != nil {
		t.Fatal(err)
	}
	b, err := OpenInvites(path)
	if err != nil {
		t.Fatal(err)
	}
	invA, err := a.Create(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	invB, err := b.Create(time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	check, err := OpenInvites(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{invA.Code, invB.Code} {
		if _, err := check.Take(code); err != nil {
			t.Fatalf("invite %s lost: %v", code, err)
		}
	}
}

func TestLimiterDropsExpiredKeys(t *testing.T) {
	l := NewLimiter(5, 20*time.Millisecond)
	for i := 0; i < 50; i++ {
		l.Allow(fmt.Sprintf("10.0.0.%d", i))
	}
	time.Sleep(50 * time.Millisecond)
	if !l.Allow("10.0.1.1") {
		t.Fatal("fresh key refused")
	}
	l.mu.Lock()
	n := len(l.hits)
	l.mu.Unlock()
	if n != 1 {
		t.Fatalf("limiter still holds %d keys, want 1", n)
	}
}

func postCheck(t *testing.T, h http.Handler, body string) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/check", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

// Checking an invite says whether it would work, and doesn't use it up.
func TestCheckInvite(t *testing.T) {
	s, invites, _ := newTestServer(t, nil)
	inv, err := invites.Create(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	for i := 0; i < 2; i++ {
		if code := postCheck(t, h, `{"invite":"`+inv.Code+`"}`); code != http.StatusOK {
			t.Fatalf("check %d: status = %d", i, code)
		}
	}
	if code := postCheck(t, h, `{"invite":"nope"}`); code != http.StatusForbidden {
		t.Fatalf("unknown code: status = %d", code)
	}
	if code := postCheck(t, h, `{}`); code != http.StatusBadRequest {
		t.Fatalf("no code: status = %d", code)
	}

	if rec := postJoin(t, h, `{"invite":"`+inv.Code+`","name":"Sam"}`); rec.Code != http.StatusOK {
		t.Fatalf("join after checks: status = %d, body %s", rec.Code, rec.Body)
	}
	if code := postCheck(t, h, `{"invite":"`+inv.Code+`"}`); code != http.StatusForbidden {
		t.Fatalf("used code: status = %d", code)
	}

	expired, err := invites.Create(-time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if code := postCheck(t, h, `{"invite":"`+expired.Code+`"}`); code != http.StatusForbidden {
		t.Fatalf("expired code: status = %d", code)
	}
}
