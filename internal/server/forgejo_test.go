package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
