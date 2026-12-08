package join

import (
	"encoding/json"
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
			RepoURL:  "https://forge.example.com/studio/game.git",
		})
	}))
	defer srv.Close()

	resp, err := Join(srv.URL, "abc", "Sam")
	if err != nil {
		t.Fatal(err)
	}
	if resp.User != "sam" || resp.Token != "tok" || resp.RepoURL == "" {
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
