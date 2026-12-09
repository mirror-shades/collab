package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A fresh forge: no org, no team. EnsureOrg makes both, AddMember uses the team.
func TestEnsureOrgAndAddMember(t *testing.T) {
	var calls []string
	orgMade := false
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		if r.Header.Get("Authorization") != "token admin" {
			t.Errorf("auth = %q", r.Header.Get("Authorization"))
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/orgs/studio":
			if !orgMade {
				http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
				return
			}
			w.Write([]byte(`{}`))
		case "POST /api/v1/orgs":
			orgMade = true
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{}`))
		case "GET /api/v1/orgs/studio/teams":
			w.Write([]byte(`[{"id":1,"name":"Owners"}]`))
		case "POST /api/v1/orgs/studio/teams":
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if body["name"] != TeamName || body["includes_all_repositories"] != true || body["can_create_org_repo"] != true {
				t.Errorf("team body = %v", body)
			}
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"id":7}`))
		case "PUT /api/v1/teams/7/members/sam":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.Error(w, "", http.StatusTeapot)
		}
	}))
	defer ts.Close()

	f := NewForgejo(ts.URL, "admin", "studio")
	if err := f.EnsureOrg(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := f.AddMember(context.Background(), "sam"); err != nil {
		t.Fatal(err)
	}
	if calls[len(calls)-1] != "PUT /api/v1/teams/7/members/sam" {
		t.Fatalf("calls = %v", calls)
	}
}

// An old token without read:user: the forge refuses /user with 403, and
// the token list proves whose it is.
func TestRefreshTokenOldScopes(t *testing.T) {
	const old = "0123456789abcdef0123456789abcdef89abcdef"
	var pw string
	deleted := false
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		basicOK := auth == "Basic "+base64.StdEncoding.EncodeToString([]byte("sam:"+pw))
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/user":
			switch auth {
			case "token " + old, "token " + "ffffffffffffffffffffffffffffffff0000000a":
				http.Error(w, `{"message":"token does not have at least one of required scope(s): [read:user]"}`, http.StatusForbidden)
			default:
				http.Error(w, `{"message":"token is required"}`, http.StatusUnauthorized)
			}
		case "PATCH /api/v1/admin/users/sam":
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			pw, _ = body["password"].(string)
			w.Write([]byte(`{}`))
		case "GET /api/v1/users/sam/tokens":
			if !basicOK {
				http.Error(w, "", http.StatusUnauthorized)
				return
			}
			w.Write([]byte(`[{"id":3,"name":"collab-launcher","token_last_eight":"89abcdef"}]`))
		case "POST /api/v1/users/sam/tokens":
			var body struct {
				Name   string   `json:"name"`
				Scopes []string `json:"scopes"`
			}
			json.NewDecoder(r.Body).Decode(&body)
			if !basicOK || !strings.HasPrefix(body.Name, "collab-launcher-") || len(body.Scopes) != len(tokenScopes) {
				t.Errorf("mint: basic %v, body %+v", basicOK, body)
			}
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"sha1":"fresh"}`))
		case "DELETE /api/v1/users/sam/tokens/3":
			deleted = basicOK
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.Error(w, "", http.StatusTeapot)
		}
	}))
	defer ts.Close()

	f := NewForgejo(ts.URL, "admin", "studio")
	got, err := f.RefreshToken(context.Background(), "sam", old)
	if err != nil || got != "fresh" || !deleted {
		t.Fatalf("got %q, err %v, old deleted %v", got, err, deleted)
	}

	// someone's live token, but its last eight are not on sam's list
	if _, err := f.RefreshToken(context.Background(), "sam", "ffffffffffffffffffffffffffffffff0000000a"); !errors.Is(err, ErrBadToken) {
		t.Fatalf("unknown token: err = %v", err)
	}
	if _, err := f.RefreshToken(context.Background(), "sam", "made-up"); !errors.Is(err, ErrBadToken) {
		t.Fatalf("dead token: err = %v", err)
	}
}

// mintToken falls back to the broad "all" scope only when the forge turns
// the scopes down, never on a server error.
func TestMintTokenScopeFallback(t *testing.T) {
	cases := []struct {
		name       string
		status     int // reply to the scoped request
		wantAll    bool
		wantErr    bool
		wantStatus int
	}{
		{"scopes not understood (422)", http.StatusUnprocessableEntity, true, false, 0},
		{"scopes not understood (400)", http.StatusBadRequest, true, false, 0},
		{"server error", http.StatusInternalServerError, false, true, http.StatusInternalServerError},
		{"bad password", http.StatusUnauthorized, false, true, http.StatusUnauthorized},
		{"forbidden", http.StatusForbidden, false, true, http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			askedAll := false
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method+" "+r.URL.Path != "POST /api/v1/users/sam/tokens" {
					t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
					http.Error(w, "", http.StatusTeapot)
					return
				}
				var body struct {
					Scopes []string `json:"scopes"`
				}
				json.NewDecoder(r.Body).Decode(&body)
				if len(body.Scopes) == 1 && body.Scopes[0] == "all" {
					askedAll = true
					w.WriteHeader(http.StatusCreated)
					w.Write([]byte(`{"sha1":"broad"}`))
					return
				}
				http.Error(w, `{"message":"nope"}`, tc.status)
			}))
			defer ts.Close()

			f := NewForgejo(ts.URL, "admin", "studio")
			got, err := f.mintToken(context.Background(), "sam", "pw", "collab-launcher")
			if askedAll != tc.wantAll {
				t.Fatalf("asked for all scopes = %v, want %v", askedAll, tc.wantAll)
			}
			if tc.wantErr {
				if err == nil || !isStatus(err, tc.wantStatus) {
					t.Fatalf("err = %v, want status %d", err, tc.wantStatus)
				}
				return
			}
			if err != nil || got != "broad" {
				t.Fatalf("got %q, err %v", got, err)
			}
		})
	}

	// a network failure (the connection drops) must not fall back either
	askedAll := false
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Scopes []string `json:"scopes"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		if len(body.Scopes) == 1 && body.Scopes[0] == "all" {
			askedAll = true
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"sha1":"broad"}`))
			return
		}
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		conn.Close()
	}))
	defer ts.Close()
	f := NewForgejo(ts.URL, "admin", "studio")
	if _, err := f.mintToken(context.Background(), "sam", "pw", "collab-launcher"); err == nil || askedAll {
		t.Fatalf("dropped connection: err = %v, asked for all scopes = %v", err, askedAll)
	}
}
