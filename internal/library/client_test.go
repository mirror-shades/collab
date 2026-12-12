package library

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClient(t *testing.T) {
	mux := http.NewServeMux()
	auth := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Authorization") != "token tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return false
		}
		return true
	}
	mux.HandleFunc("GET /api/library", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		if r.URL.Query().Get("q") != "tile" || r.URL.Query().Get("tag") != "top-down" {
			t.Errorf("query = %q", r.URL.RawQuery)
		}
		json.NewEncoder(w).Encode(map[string]any{"packs": []Pack{
			{ID: "kenney-tiles", Name: "Kenney Tiles", License: "CC0-1.0", FileCount: 2, Bytes: 10},
		}})
	})
	mux.HandleFunc("GET /api/library/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		if r.PathValue("id") != "kenney-tiles" {
			http.Error(w, `{"error":"no such asset pack"}`, http.StatusNotFound)
			return
		}
		json.NewEncoder(w).Encode(Pack{ID: "kenney-tiles", Name: "Kenney Tiles", Files: []File{{Path: "tiles/grass.png", Size: 5}}})
	})
	mux.HandleFunc("GET /api/library/{id}/files/{path...}", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		if r.PathValue("id") != "kenney-tiles" || r.PathValue("path") != "tiles/grass.png" {
			http.Error(w, `{"error":"no such file"}`, http.StatusNotFound)
			return
		}
		w.Write([]byte("grass"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c, err := NewClient(srv.URL, "tok")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	packs, err := c.List(ctx, "tile", "top-down")
	if err != nil || len(packs) != 1 || packs[0].ID != "kenney-tiles" {
		t.Fatalf("List = %+v, %v", packs, err)
	}
	p, err := c.Get(ctx, "kenney-tiles")
	if err != nil || len(p.Files) != 1 {
		t.Fatalf("Get = %+v, %v", p, err)
	}
	b, err := c.Download(ctx, "kenney-tiles", "tiles/grass.png")
	if err != nil || string(b) != "grass" {
		t.Fatalf("Download = %q, %v", b, err)
	}
	if _, err := c.Get(ctx, "nope"); err == nil || errors.Is(err, ErrOff) {
		t.Fatalf("missing pack: %v", err)
	}

	// a server without the routes is off, not an error to retry
	old := httptest.NewServer(http.NewServeMux())
	defer old.Close()
	c2, err := NewClient(old.URL, "tok")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c2.List(ctx, "", ""); !errors.Is(err, ErrOff) {
		t.Fatalf("no routes: %v", err)
	}
}
