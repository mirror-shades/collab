package join

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseInvite(t *testing.T) {
	cases := []struct {
		name       string
		arg        string
		fallback   string
		wantServer string
		wantCode   string
		wantErr    bool
	}{
		{"bare code", "abc123", "https://git.example.com", "https://git.example.com", "abc123", false},
		{"full link", "https://git.example.com/join/abc123", "", "https://git.example.com", "abc123", false},
		{"trailing slash", "https://git.example.com/join/abc123/", "", "https://git.example.com", "abc123", false},
		{"bare without server", "abc123", "", "", "", true},
		{"plain http link", "http://git.example.com/join/abc123", "", "", "", true},
		{"http loopback link", "http://127.0.0.1:8080/join/abc123", "", "http://127.0.0.1:8080", "abc123", false},
		{"http localhost link", "http://localhost:8080/join/abc123", "", "http://localhost:8080", "abc123", false},
		{"http ipv6 loopback link", "http://[::1]:8080/join/abc123", "", "http://[::1]:8080", "abc123", false},
		{"other scheme", "ftp://git.example.com/join/abc123", "", "", "", true},
		{"no host", "https:///join/abc123", "", "", "", true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			server, code, err := ParseInvite(c.arg, c.fallback)
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, c.wantErr)
			}
			if server != c.wantServer || code != c.wantCode {
				t.Fatalf("got (%q, %q), want (%q, %q)", server, code, c.wantServer, c.wantCode)
			}
		})
	}
}

func TestJoin(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/join" {
			t.Errorf("path = %q", r.URL.Path)
		}
		var req map[string]string
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("bad request body: %v", err)
		}
		if req["invite"] != "abc" || req["name"] != "Sam" {
			t.Errorf("request = %v", req)
		}
		json.NewEncoder(w).Encode(Response{
			User:     "sam",
			Token:    "tok",
			ForgeURL: "https://forge.example.com",
			Org:      "studio",
		})
	}))
	defer srv.Close()

	resp, err := Join(srv.URL, "abc", "Sam")
	if err != nil {
		t.Fatal(err)
	}
	if resp.User != "sam" || resp.Token != "tok" || resp.Org != "studio" {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestJoinInvalidInvite(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]string{"error": "invalid invite"})
	}))
	defer srv.Close()

	_, err := Join(srv.URL, "nope", "Sam")
	if err == nil || !strings.Contains(err.Error(), "invalid invite") {
		t.Fatalf("err = %v, want invalid invite", err)
	}
}

// joinServer answers /api/join with resp.
func joinServer(t *testing.T, resp map[string]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(resp)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestJoinRejectsInsecureOrBadForgeURL(t *testing.T) {
	cases := map[string]string{
		"plain http":  "http://forge.example.com",
		"no scheme":   "forge.example.com",
		"no host":     "https://",
		"unparseable": "https://forge example.com:port",
		"other":       "ftp://forge.example.com",
	}
	for name, forge := range cases {
		t.Run(name, func(t *testing.T) {
			srv := joinServer(t, map[string]string{
				"user": "sam", "token": "tok", "forge_url": forge, "org": "studio",
			})
			if resp, err := Join(srv.URL, "abc", "Sam"); err == nil {
				t.Fatalf("forge_url %q accepted: %+v", forge, resp)
			}
		})
	}
}

func TestJoinAllowsLoopbackForgeURL(t *testing.T) {
	for _, forge := range []string{"http://127.0.0.1:3000", "http://localhost:3000", "http://[::1]:3000"} {
		srv := joinServer(t, map[string]string{
			"user": "sam", "token": "tok", "forge_url": forge, "org": "studio",
		})
		if _, err := Join(srv.URL, "abc", "Sam"); err != nil {
			t.Errorf("forge_url %q: %v", forge, err)
		}
	}
}

func TestJoinRejectsLineBreaks(t *testing.T) {
	cases := map[string]map[string]string{
		"token LF":  {"user": "sam", "token": "tok\nhost=evil.example.com"},
		"token CR":  {"user": "sam", "token": "tok\r"},
		"user LF":   {"user": "sam\npassword=x", "token": "tok"},
		"user CRLF": {"user": "sam\r\n", "token": "tok"},
	}
	for name, resp := range cases {
		t.Run(name, func(t *testing.T) {
			resp["forge_url"] = "https://forge.example.com"
			resp["org"] = "studio"
			srv := joinServer(t, resp)
			if _, err := Join(srv.URL, "abc", "Sam"); err == nil {
				t.Fatal("a user or token with a line break was accepted")
			}
		})
	}
}

func TestPostRejectsPlainHTTPServer(t *testing.T) {
	// nothing listens there: the refusal must come before any request
	_, err := Refresh("http://collab.example.com", "sam", "tok")
	if err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("err = %v, want an https refusal", err)
	}
}

func TestCheck(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/check" {
			http.NotFound(w, r)
			return
		}
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in["invite"] != "good" {
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid invite"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	}))
	defer srv.Close()

	if err := Check(srv.URL, "good"); err != nil {
		t.Fatalf("good code: %v", err)
	}
	if err := Check(srv.URL, "bad"); err == nil || !strings.Contains(err.Error(), "invalid invite") {
		t.Fatalf("bad code: %v", err)
	}

	old := httptest.NewServer(http.NotFoundHandler())
	defer old.Close()
	if err := Check(old.URL, "good"); !errors.Is(err, ErrOldServer) {
		t.Fatalf("old server: %v", err)
	}
	// the forge behind an older deploy's proxy
	forge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusMethodNotAllowed)
	}))
	defer forge.Close()
	if err := Check(forge.URL, "good"); !errors.Is(err, ErrOldServer) {
		t.Fatalf("forge 405: %v", err)
	}
}
