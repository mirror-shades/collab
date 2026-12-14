package packs

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClientListAndDownload(t *testing.T) {
	pack := Pack{
		ID: "kenney-dungeon", Name: "Tiny Dungeon", Kind: "tiles", Author: "Kenney",
		License: "CC0-1.0", Source: "https://kenney.nl/assets/tiny-dungeon",
		Files: []File{{Path: "tiles/grass.png", Size: 5}},
	}
	var since string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/packs", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token tok" {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":"token not recognized"}`))
			return
		}
		since = r.URL.Query().Get("since")
		if since == "v1" {
			json.NewEncoder(w).Encode(map[string]any{"version": "v1", "unchanged": true})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"version": "v1", "packs": []Pack{pack}})
	})
	mux.HandleFunc("GET /api/packs/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") != pack.ID {
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"error":"no such asset pack"}`))
			return
		}
		json.NewEncoder(w).Encode(pack)
	})
	mux.HandleFunc("GET /api/packs/{id}/files/{path...}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("path") != "tiles/grass.png" {
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"error":"no such file"}`))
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
	idx, err := c.List(ctx, "")
	if err != nil || len(idx.Packs) != 1 || idx.Packs[0].Name != pack.Name || since != "" {
		t.Fatalf("list: %+v %v (since %q)", idx, err, since)
	}
	idx, err = c.List(ctx, "v1")
	if err != nil || !idx.Unchanged || len(idx.Packs) != 0 || since != "v1" {
		t.Fatalf("since: %+v %v (since %q)", idx, err, since)
	}
	one, err := c.Get(ctx, pack.ID)
	if err != nil || len(one.Files) != 1 || one.Files[0].Path != "tiles/grass.png" {
		t.Fatalf("get: %+v %v", one, err)
	}
	body, err := c.Download(ctx, pack.ID, "tiles/grass.png")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(body)
	body.Close()
	if string(b) != "grass" {
		t.Fatalf("download = %q", b)
	}
}

func TestClientErrors(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/packs", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	mux.HandleFunc("GET /api/packs/gone", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`{"error":"no such asset pack"}`))
	})
	mux.HandleFunc("GET /api/packs/wrong-token", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":"token not recognized"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c, _ := NewClient(srv.URL, "tok")
	ctx := context.Background()
	if _, err := c.List(ctx, ""); !errors.Is(err, ErrOff) {
		t.Fatalf("plain 404 = %v", err)
	}
	if _, err := c.Get(ctx, "gone"); err == nil || errors.Is(err, ErrOff) || err.Error() != "no such asset pack" {
		t.Fatalf("missing pack = %v", err)
	}
	if _, err := c.Get(ctx, "wrong-token"); err == nil || !strings.Contains(err.Error(), "sign-in") {
		t.Fatalf("bad token = %v", err)
	}
	if _, err := NewClient(srv.URL, ""); err == nil {
		t.Error("a client without a token was accepted")
	}
}

func TestFolder(t *testing.T) {
	for kind, want := range map[string]string{
		"tiles":   "assets/art/tiles",
		"sprites": "assets/art/characters",
		"ui":      "assets/art/ui",
		"sfx":     "assets/audio/sfx",
		"music":   "assets/audio/music",
		"other":   "assets/art",
	} {
		if got := Folder(kind); got != want {
			t.Errorf("Folder(%q) = %q, want %q", kind, got, want)
		}
	}
}
