package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"collab/internal/config"
	"collab/internal/packs"
)

// fakePackServer plays collab-server's /api/packs routes.
type fakePackServer struct {
	mu      sync.Mutex
	version string
	items   map[string]packs.Pack
	data    map[string]map[string]string // id -> path -> content
	lists   int
	srv     *httptest.Server
}

func newFakePackServer() *fakePackServer {
	return &fakePackServer{
		version: "v1",
		items: map[string]packs.Pack{
			"kenney-dungeon": {
				ID: "kenney-dungeon", Name: "Tiny Dungeon", Kind: "tiles",
				Author: "Kenney", License: "CC0-1.0",
				Source:      "https://kenney.nl/assets/tiny-dungeon",
				Description: "16x16 dungeon tiles", Tags: []string{"dungeon", "16x16"},
				FileCount: 2, Bytes: 11, Thumb: []byte("PNG"),
				Files: []packs.File{
					{Path: "tiles/grass.png", Size: 5},
					{Path: "LICENSE.txt", Size: 7},
				},
			},
		},
		data: map[string]map[string]string{
			"kenney-dungeon": {"tiles/grass.png": "grass", "LICENSE.txt": "license"},
		},
	}
}

func (f *fakePackServer) start(t *testing.T) string {
	t.Helper()
	reply := func(w http.ResponseWriter, code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(v)
	}
	allowed := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Authorization") != "token tok-sam" {
			reply(w, http.StatusUnauthorized, map[string]string{"error": "token not recognized"})
			return false
		}
		return true
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/packs", func(w http.ResponseWriter, r *http.Request) {
		if !allowed(w, r) {
			return
		}
		f.mu.Lock()
		f.lists++
		version := f.version
		list := []packs.Pack{}
		for _, p := range f.items {
			it := p
			it.Files = nil
			list = append(list, it)
		}
		f.mu.Unlock()
		if r.URL.Query().Get("since") == version {
			reply(w, http.StatusOK, map[string]any{"version": version, "unchanged": true})
			return
		}
		reply(w, http.StatusOK, map[string]any{"version": version, "packs": list})
	})
	mux.HandleFunc("GET /api/packs/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !allowed(w, r) {
			return
		}
		f.mu.Lock()
		p, ok := f.items[r.PathValue("id")]
		f.mu.Unlock()
		if !ok {
			reply(w, http.StatusNotFound, map[string]string{"error": "no such asset pack"})
			return
		}
		reply(w, http.StatusOK, p)
	})
	mux.HandleFunc("GET /api/packs/{id}/files/{path...}", func(w http.ResponseWriter, r *http.Request) {
		if !allowed(w, r) {
			return
		}
		f.mu.Lock()
		body, ok := f.data[r.PathValue("id")][r.PathValue("path")]
		f.mu.Unlock()
		if !ok {
			reply(w, http.StatusNotFound, map[string]string{"error": "no such file"})
			return
		}
		w.Write([]byte(body))
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f.srv.URL
}

// packsApp makes an App whose game is empty and whose server is f.
func packsApp(t *testing.T, f *fakePackServer) (*App, string) {
	t.Helper()
	url := f.start(t)
	game := t.TempDir()
	if err := os.WriteFile(filepath.Join(game, "project.godot"), []byte("; game"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := assetServer
	assetServer = func() (string, string, string) { return url, "tok-sam", "Sam" }
	t.Cleanup(func() { assetServer = old })
	t.Setenv("COLLAB_CONFIG_DIR", t.TempDir())
	return &App{cfg: &config.Config{GameDir: game, Name: "Sam"}}, game
}

func TestPacksListCachesAndFallsBack(t *testing.T) {
	f := newFakePackServer()
	a, _ := packsApp(t, f)

	cat, err := a.PacksList()
	if err != nil || cat.Cached || len(cat.Packs) != 1 {
		t.Fatalf("list: %+v %v", cat, err)
	}
	it := cat.Packs[0]
	if it.ID != "kenney-dungeon" || it.Folder != "assets/art/tiles" || string(it.Thumb) != "PNG" || it.Files != nil {
		t.Fatalf("pack = %+v", it)
	}
	if p, err := config.Sub("packs.json"); err != nil {
		t.Fatal(err)
	} else if _, err := os.Stat(p); err != nil {
		t.Fatalf("cache not written: %v", err)
	}

	// the second call says "unchanged" and still returns the cached packs
	if cat, err := a.PacksList(); err != nil || cat.Cached || len(cat.Packs) != 1 {
		t.Fatalf("second list: %+v %v", cat, err)
	}
	f.mu.Lock()
	lists := f.lists
	f.mu.Unlock()
	if lists != 2 {
		t.Fatalf("list calls = %d", lists)
	}

	// with the server gone, the last copy still opens the tab
	f.srv.Close()
	cat, err = a.PacksList()
	if err != nil || !cat.Cached || len(cat.Packs) != 1 || cat.Packs[0].Folder != "assets/art/tiles" {
		t.Fatalf("offline: %+v %v", cat, err)
	}
	if _, err := a.PacksShow("kenney-dungeon"); err == nil {
		t.Fatal("show worked with the server gone")
	}
}

func TestPacksShow(t *testing.T) {
	a, _ := packsApp(t, newFakePackServer())
	it, err := a.PacksShow("kenney-dungeon")
	if err != nil || len(it.Files) != 2 || it.Files[0].Path != "tiles/grass.png" {
		t.Fatalf("show: %+v %v", it, err)
	}
	if _, err := a.PacksShow("nope"); err == nil || !strings.Contains(err.Error(), "no such asset pack") {
		t.Fatalf("missing pack: %v", err)
	}
}

func TestPacksAddWholePack(t *testing.T) {
	a, game := packsApp(t, newFakePackServer())

	where, err := a.PacksAdd("kenney-dungeon", "", "", false)
	if err != nil || where != "assets/art/tiles/kenney-dungeon" {
		t.Fatalf("add: %q %v", where, err)
	}
	dir := filepath.Join(game, "assets", "art", "tiles", "kenney-dungeon")
	for path, want := range map[string]string{
		filepath.Join("tiles", "grass.png"): "grass",
		"LICENSE.txt":                       "license",
	} {
		if b, err := os.ReadFile(filepath.Join(dir, path)); err != nil || string(b) != want {
			t.Errorf("%s = %q %v", path, b, err)
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rec packRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatal(err)
	}
	if rec.ID != "kenney-dungeon" || rec.License != "CC0-1.0" || rec.Source != "https://kenney.nl/assets/tiny-dungeon" {
		t.Fatalf("library.json = %+v", rec)
	}
	files := append([]string{}, rec.Files...)
	sort.Strings(files)
	if strings.Join(files, ",") != "LICENSE.txt,tiles/grass.png" {
		t.Fatalf("library.json files = %v", rec.Files)
	}

	creditsPath := filepath.Join(game, "CREDITS.md")
	credits, err := os.ReadFile(creditsPath)
	if err != nil {
		t.Fatal(err)
	}
	line := "- Tiny Dungeon — Kenney — CC0-1.0 — https://kenney.nl/assets/tiny-dungeon"
	if !strings.Contains(string(credits), line) || !strings.Contains(string(credits), "## Free assets") {
		t.Fatalf("CREDITS.md = %s", credits)
	}

	if _, err := a.PacksAdd("kenney-dungeon", "", "", false); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("second add: %v", err)
	}
	if _, err := a.PacksAdd("kenney-dungeon", "", "", true); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	credits, _ = os.ReadFile(creditsPath)
	if n := strings.Count(string(credits), "https://kenney.nl/assets/tiny-dungeon"); n != 1 {
		t.Fatalf("credit written %d times:\n%s", n, credits)
	}

	for _, bad := range []string{"..", filepath.Dir(game), filepath.Join(game, "outside"), ".collab"} {
		if _, err := a.PacksAdd("kenney-dungeon", bad, "x", false); err == nil {
			t.Errorf("added into %q", bad)
		}
	}
	outside := t.TempDir()
	link := filepath.Join(game, "linked")
	if err := os.Symlink(outside, link); err == nil {
		if _, err := a.PacksAdd("kenney-dungeon", "linked", "x", false); err == nil {
			t.Error("added through a symlink outside the game")
		}
	}
	if _, err := a.PacksAdd("kenney-dungeon", "assets/art", "Bad Name", false); err == nil {
		t.Error("a bad name was accepted")
	}
	if _, err := a.PacksAdd("nope", "", "", false); err == nil {
		t.Error("an unknown pack was added")
	}
}

func TestAddCreditLine(t *testing.T) {
	line := "- Tiny Dungeon — Kenney — CC0-1.0 — https://kenney.nl/x"
	cases := []struct {
		name string
		in   string
	}{
		{"empty", ""},
		{"no heading", "# Credits\n\n- something else\n"},
		{"heading only", "# Credits\n\n## Free assets"},
		{"existing section", "# Credits\n\n## Free assets\n\n- old pack\n\n## Sounds\n"},
		{"heading at end", "# Credits\n\n## Free assets\n"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			out := addCreditLine(tt.in, line)
			if !strings.Contains(out, "## Free assets\n\n"+line+"\n") {
				t.Fatalf("line not under the heading:\n%s", out)
			}
			if strings.Count(out, "## Free assets") != 1 {
				t.Fatalf("heading count wrong:\n%s", out)
			}
			// adding it again does not duplicate it (callers check the source first)
			again := addCreditLine(out, "- other")
			if !strings.Contains(again, line) || !strings.Contains(again, "- other") {
				t.Fatalf("second line not inserted under the heading:\n%s", again)
			}
		})
	}
}

func TestPackImportRollback(t *testing.T) {
	a, game := packsApp(t, newFakePackServer())
	dest := filepath.Join(game, "assets", "old")
	for _, dir := range []string{dest, filepath.Join(game, "CREDITS.md")} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	marker := filepath.Join(dest, "original")
	if err := os.WriteFile(marker, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := a.PacksAdd("kenney-dungeon", "assets", "old", true); err == nil || !strings.Contains(err.Error(), "CREDITS.md") {
		t.Fatalf("expected credit failure, got %v", err)
	}
	if b, err := os.ReadFile(marker); err != nil || string(b) != "old" {
		t.Fatalf("original missing: %v", err)
	}
}

func TestPackManifestPaths(t *testing.T) {
	for _, name := range []string{"..", "../x", "/x", "a/../x", "a//x", "C:/x", "LIBRARY.JSON", "a\\b"} {
		if _, err := packFilePath(name); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
}
