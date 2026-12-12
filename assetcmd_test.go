package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"collab/internal/art"
	"collab/internal/library"
	"collab/internal/pixellab"
	"collab/internal/server"
)

// fakeArtServer plays collab-server's /api/assets routes.
type fakeArtServer struct {
	mu       sync.Mutex
	requests []string          // "kind" per POST, in order
	bodies   []map[string]any  // their bodies
	polls    int               // job polls before it completes
	status   int               // force this status on POSTs
	results  map[string]string // kind -> finished result JSON
}

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func (f *fakeArtServer) start(t *testing.T) string {
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("POST /api/assets/{kind}", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token tok-sam" {
			reply(w, 401, map[string]string{"error": "token not recognized"})
			return
		}
		kind := r.PathValue("kind")
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.requests = append(f.requests, kind)
		f.bodies = append(f.bodies, body)
		f.mu.Unlock()
		if f.status != 0 {
			reply(w, f.status, map[string]string{"error": "the studio is out of Pixel Lab credits"})
			return
		}
		switch kind {
		case "image":
			reply(w, 200, art.Result{Status: "completed", Images: []art.Image{{Name: "image", PNG: []byte("knight")}}})
		case "unzoom":
			reply(w, 200, art.Result{Status: "completed", Images: []art.Image{{Name: "unzoom", PNG: pngOf(t, 64, 64)}}})
		default:
			reply(w, 202, art.Result{Job: "job-" + kind, Status: "processing"})
		}
	})
	mux.HandleFunc("GET /api/assets/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.polls--
		left := f.polls
		f.mu.Unlock()
		if left > 0 {
			reply(w, 200, art.Result{Job: r.PathValue("id"), Status: "processing"})
			return
		}
		kind := strings.TrimPrefix(r.PathValue("id"), "job-")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(f.results[kind]))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

func setupAssetCmd(t *testing.T, f *fakeArtServer) (game string, run func(args ...string) (int, string, string)) {
	t.Helper()
	url := f.start(t)
	game = t.TempDir()
	os.WriteFile(filepath.Join(game, "project.godot"), []byte("; game"), 0o644)

	oldServer, oldGame, oldPoll := assetServer, assetGameDir, assetPoll
	assetServer = func() (string, string, string) { return url, "tok-sam", "Sam" }
	assetGameDir = func() (string, error) { return game, nil }
	assetPoll = time.Millisecond
	t.Cleanup(func() { assetServer, assetGameDir, assetPoll = oldServer, oldGame, oldPoll })

	return game, func(args ...string) (int, string, string) {
		var out, errOut bytes.Buffer
		code := runAssetCommand(args, &out, &errOut)
		return code, out.String(), errOut.String()
	}
}

func readRecord(t *testing.T, dir string) art.Record {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "asset.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rec art.Record
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatal(err)
	}
	return rec
}

func TestAssetImage(t *testing.T) {
	f := &fakeArtServer{}
	game, run := setupAssetCmd(t, f)

	code, out, errOut := run("image", "knight", "a small knight", "--size", "32x48", "--no-bg", "--view", "low-top-down")
	if code != 0 {
		t.Fatalf("code %d: %s", code, errOut)
	}
	dir := filepath.Join(game, "assets", "generated", "images", "knight")
	if b, _ := os.ReadFile(filepath.Join(dir, "image.png")); string(b) != "knight" {
		t.Fatalf("image.png = %q; out %s", b, out)
	}
	rec := readRecord(t, dir)
	if rec.Kind != "image" || rec.Description != "a small knight" || rec.By != "Sam" ||
		len(rec.Files) != 1 || rec.Settings["size"] != "32x48" || rec.Command[0] != "asset" {
		t.Fatalf("asset.json = %+v", rec)
	}
	body := f.bodies[0]
	if body["width"] != float64(32) || body["height"] != float64(48) || body["no_background"] != true ||
		body["view"] != "low top-down" || body["game"] != filepath.Base(game) {
		t.Fatalf("request = %v", body)
	}
	if !strings.Contains(out, "assets/generated/images/knight/") {
		t.Fatalf("out = %s", out)
	}

	// the same name again is refused before anything is spent
	if code, _, errOut := run("image", "knight", "another knight"); code != 1 || !strings.Contains(errOut, "already exists") {
		t.Fatalf("second run: %d %s", code, errOut)
	}
	if len(f.requests) != 1 {
		t.Fatalf("requests = %v", f.requests)
	}
	if code, _, errOut := run("image", "knight", "a red knight", "--replace"); code != 0 {
		t.Fatalf("replace: %s", errOut)
	}
	if readRecord(t, dir).Description != "a red knight" {
		t.Fatal("not replaced")
	}
	leftovers, _ := filepath.Glob(filepath.Join(game, "assets", "generated", "images", ".*"))
	if len(leftovers) != 0 {
		t.Fatalf("temp folders left: %v", leftovers)
	}
}

func TestAssetCharacterWaitsForTheJob(t *testing.T) {
	f := &fakeArtServer{polls: 3, results: map[string]string{
		"character": `{"job":"job-character","status":"completed","images":[{"name":"north","png":"bm9ydGg="},{"name":"south","png":"c291dGg="}],"data":{"id":"char-1","rotation_urls":{"north":"x"}}}`,
	}}
	game, run := setupAssetCmd(t, f)
	code, out, errOut := run("character", "hero", "a hero")
	if code != 0 {
		t.Fatalf("code %d: %s", code, errOut)
	}
	dir := filepath.Join(game, "assets", "generated", "characters", "hero")
	if b, _ := os.ReadFile(filepath.Join(dir, "south.png")); string(b) != "south" {
		t.Fatalf("south.png = %q", b)
	}
	rec := readRecord(t, dir)
	if rec.Job != "job-character" || strings.Join(rec.Files, ",") != "north.png,south.png" || !strings.Contains(string(rec.PixelLab), "char-1") {
		t.Fatalf("asset.json = %+v", rec)
	}
	if !strings.Contains(out, "Drawing character") {
		t.Fatalf("out = %s", out)
	}
}

func TestAssetAnimateShrinksBigReference(t *testing.T) {
	f := &fakeArtServer{results: map[string]string{
		"animate": `{"job":"job-animate","status":"completed","images":[{"name":"images-00","png":"MA=="},{"name":"images-01","png":"MQ=="}],"data":{"images":[{"image":"images-00"},{"image":"images-01"}]}}`,
	}}
	game, run := setupAssetCmd(t, f)
	os.WriteFile(filepath.Join(game, "big.png"), pngOf(t, 512, 512), 0o644)

	code, _, errOut := run("animate", "hero_walk", "walk to the right", "--from", filepath.Join(game, "big.png"), "--frames", "6")
	if code != 0 {
		t.Fatalf("code %d: %s", code, errOut)
	}
	if strings.Join(f.requests, ",") != "unzoom,animate" {
		t.Fatalf("requests = %v", f.requests)
	}
	dir := filepath.Join(game, "assets", "generated", "animations", "hero_walk")
	rec := readRecord(t, dir)
	if strings.Join(rec.Files, ",") != "frame-00.png,frame-01.png" || !strings.Contains(string(rec.PixelLab), `"file": "frame-01.png"`) ||
		rec.Settings["from"] != "big.png" {
		t.Fatalf("asset.json = %+v %s", rec, rec.PixelLab)
	}
}

func TestAssetStopsWhenArtIsUnavailable(t *testing.T) {
	f := &fakeArtServer{status: http.StatusPaymentRequired}
	_, run := setupAssetCmd(t, f)
	if code, _, errOut := run("image", "x", "y"); code != 2 || !strings.Contains(errOut, "out of Pixel Lab credits") {
		t.Fatalf("no credits: %d %s", code, errOut)
	}

	f2 := &fakeArtServer{status: http.StatusNotFound}
	_, run = setupAssetCmd(t, f2)
	if code, _, errOut := run("tileset", "beach", "sand", "water"); code != 2 || !strings.Contains(errOut, "isn't set up") {
		t.Fatalf("art off: %d %s", code, errOut)
	}
}

func TestAssetRefusesBadInput(t *testing.T) {
	f := &fakeArtServer{}
	_, run := setupAssetCmd(t, f)
	for _, args := range [][]string{
		{"image", "Big Knight", "x"},
		{"image", "knight"},
		{"animate", "walk", "walk"},
		{"character", "hero", "a hero", "--directions", "4"},
		{"image", "knight", "x", "--size", "big"},
		{"unzoom", "a.png", "../../outside.png"},
	} {
		if code, _, _ := run(args...); code != 1 {
			t.Errorf("%v: code %d", args, code)
		}
	}
	if len(f.requests) != 0 {
		t.Fatalf("sent %v", f.requests)
	}
}

// fakeMembers says every token "tok-sam" is sam.
type fakeMembers struct{}

func (fakeMembers) Member(_ context.Context, token string) (string, error) {
	if token == "tok-sam" {
		return "sam", nil
	}
	return "", server.ErrBadToken
}

// TestAssetAgainstRealServer runs the command against collab-server's own
// handlers, with only Pixel Lab faked, so both sides agree on the wire.
func TestAssetAgainstRealServer(t *testing.T) {
	var gotPL map[string]any
	pl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer studio-key" || r.URL.Path != "/create-image-pixen" {
			http.Error(w, `{"detail":"unexpected"}`, 400)
			return
		}
		json.NewDecoder(r.Body).Decode(&gotPL)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"image":{"type":"base64","base64":"data:image/png;base64,a25pZ2h0"},"usage":{"type":"usd","usd":0.01}}`))
	}))
	defer pl.Close()

	dir := t.TempDir()
	invites, _ := server.OpenInvites(filepath.Join(dir, "invites.json"))
	jobs, _ := server.OpenAssetJobs(filepath.Join(dir, "asset-jobs.json"))
	ledger, _ := server.OpenLedger(filepath.Join(dir, "spend.jsonl"))
	client := pixellab.New("studio-key")
	client.BaseURL = pl.URL
	s := server.New(invites, nil, server.Config{PublicURL: "http://x"}, nil)
	s.Assets = server.NewAssets(client, fakeMembers{}, jobs, ledger)
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	game := t.TempDir()
	oldServer, oldGame := assetServer, assetGameDir
	assetServer = func() (string, string, string) { return srv.URL, "tok-sam", "Sam" }
	assetGameDir = func() (string, error) { return game, nil }
	defer func() { assetServer, assetGameDir = oldServer, oldGame }()

	var out, errOut bytes.Buffer
	if code := runAssetCommand([]string{"image", "knight", "a knight", "--size", "32"}, &out, &errOut); code != 0 {
		t.Fatalf("code %d: %s", code, errOut.String())
	}
	if b, _ := os.ReadFile(filepath.Join(game, "assets", "generated", "images", "knight", "image.png")); string(b) != "knight" {
		t.Fatalf("image.png = %q", b)
	}
	if gotPL["description"] != "a knight" {
		t.Fatalf("Pixel Lab got %v", gotPL)
	}
	entries, _, _ := server.ReadLedger(filepath.Join(dir, "spend.jsonl"))
	if len(entries) != 1 || entries[0].Member != "sam" || entries[0].Game != filepath.Base(game) {
		t.Fatalf("ledger = %+v", entries)
	}
}

func TestAssetEditFolder(t *testing.T) {
	edited := base64.StdEncoding.EncodeToString(pngOf(t, 32, 32))
	f := &fakeArtServer{polls: 1, results: map[string]string{
		"edit": `{"job":"job-edit","status":"completed","images":[{"name":"images-00","png":"` + edited + `"},{"name":"images-01","png":"` + edited + `"}]}`,
	}}
	game, run := setupAssetCmd(t, f)
	src := filepath.Join(game, "assets", "generated", "animations", "walk")
	os.MkdirAll(src, 0o755)
	os.WriteFile(filepath.Join(src, "frame-00.png"), pngOf(t, 32, 32), 0o644)
	os.WriteFile(filepath.Join(src, "frame-01.png"), pngOf(t, 32, 32), 0o644)
	os.WriteFile(filepath.Join(src, "asset.json"), []byte(`{"kind":"animate","name":"walk"}`), 0o644)

	if code, _, errOut := run("edit", "walk-red", "make it red"); code != 1 || !strings.Contains(errOut, "--from") {
		t.Fatalf("no --from: %d %s", code, errOut)
	}
	code, out, errOut := run("edit", "walk-red", "make it red", "--from", "assets/generated/animations/walk")
	if code != 0 {
		t.Fatalf("%d %s %s", code, out, errOut)
	}
	for _, n := range []string{"frame-00.png", "frame-01.png", "asset.json"} {
		if _, err := os.Stat(filepath.Join(game, "assets", "generated", "animations", "walk-red", n)); err != nil {
			t.Errorf("%s: %v", n, err)
		}
	}
	if body := f.bodies[0]; f.requests[0] != "edit" || body["no_background"] != true || len(body["images"].([]any)) != 2 {
		t.Fatalf("request %v %v", f.requests, body)
	}
}

func TestAssetSoundCommands(t *testing.T) {
	wav := base64.StdEncoding.EncodeToString([]byte("RIFF....WAVE"))
	f := &fakeArtServer{polls: 1, results: map[string]string{
		"music": `{"job":"job-music","status":"completed","images":[{"name":"music","png":"` + wav + `","ext":"wav"}]}`,
	}}
	game, run := setupAssetCmd(t, f)

	if code, _, errOut := run("voice", "guard", "Halt!", "--voice", "darth"); code != 1 || !strings.Contains(errOut, "am_onyx") {
		t.Fatalf("unknown voice: %d %s", code, errOut)
	}
	code, out, errOut := run("music", "forest", "calm chiptune, loops", "--seconds", "30")
	if code != 0 {
		t.Fatalf("%d %s %s", code, out, errOut)
	}
	if !strings.Contains(out, "Making music") {
		t.Errorf("output: %s", out)
	}
	if _, err := os.Stat(filepath.Join(game, "assets", "generated", "music", "forest", "forest.wav")); err != nil {
		t.Fatal(err)
	}
	if body := f.bodies[0]; f.requests[0] != "music" || body["seconds"] != float64(30) || body["vocals"] != false {
		t.Fatalf("request %v %v", f.requests, body)
	}
}

// fakeLibraryServer plays collab-server's /api/library routes.
func fakeLibraryServer(t *testing.T) *httptest.Server {
	t.Helper()
	files := map[string]string{"tiles/grass.png": "grass", "readme.txt": "hello"}
	mux := http.NewServeMux()
	check := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Authorization") != "token tok-sam" {
			w.WriteHeader(http.StatusUnauthorized)
			return false
		}
		return true
	}
	mux.HandleFunc("GET /api/library", func(w http.ResponseWriter, r *http.Request) {
		if !check(w, r) {
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"packs": []library.Pack{
			{ID: "kenney-tiles", Name: "Kenney Tiles", License: "CC0-1.0", FileCount: len(files)},
		}})
	})
	mux.HandleFunc("GET /api/library/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !check(w, r) {
			return
		}
		if r.PathValue("id") != "kenney-tiles" {
			w.WriteHeader(http.StatusNotFound)
			json.NewEncoder(w).Encode(map[string]string{"error": "no such asset pack"})
			return
		}
		var list []library.File
		for p := range files {
			list = append(list, library.File{Path: p})
		}
		json.NewEncoder(w).Encode(library.Pack{
			ID: "kenney-tiles", Name: "Kenney Tiles", Author: "Kenney", License: "CC0-1.0",
			Source: "https://kenney.nl", Files: list,
		})
	})
	mux.HandleFunc("GET /api/library/{id}/files/{path...}", func(w http.ResponseWriter, r *http.Request) {
		if !check(w, r) {
			return
		}
		b, ok := files[r.PathValue("path")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			json.NewEncoder(w).Encode(map[string]string{"error": "no such file"})
			return
		}
		w.Write([]byte(b))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestAssetLibrary(t *testing.T) {
	srv := fakeLibraryServer(t)
	game := t.TempDir()
	os.WriteFile(filepath.Join(game, "project.godot"), []byte("; game"), 0o644)

	oldServer, oldGame := assetServer, assetGameDir
	assetServer = func() (string, string, string) { return srv.URL, "tok-sam", "Sam" }
	assetGameDir = func() (string, error) { return game, nil }
	defer func() { assetServer, assetGameDir = oldServer, oldGame }()
	run := func(args ...string) (int, string, string) {
		var out, errOut bytes.Buffer
		code := runAssetCommand(args, &out, &errOut)
		return code, out.String(), errOut.String()
	}

	code, out, errOut := run("library", "list")
	if code != 0 || !strings.Contains(out, "kenney-tiles") {
		t.Fatalf("list: %d %s %s", code, out, errOut)
	}

	code, out, errOut = run("library", "get", "kenney-tiles")
	if code != 0 {
		t.Fatalf("get: %d %s %s", code, out, errOut)
	}
	root := filepath.Join(game, "assets", "library", "kenney-tiles")
	if b, err := os.ReadFile(filepath.Join(root, "tiles", "grass.png")); err != nil || string(b) != "grass" {
		t.Fatalf("grass = %q, %v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(root, "library.json")); err != nil || !strings.Contains(string(b), "CC0-1.0") {
		t.Fatalf("library.json = %s, %v", b, err)
	}
	if !strings.Contains(out, "CREDITS.md") {
		t.Errorf("no credit hint: %s", out)
	}

	if code, _, _ := run("library", "get", "kenney-tiles"); code == 0 {
		t.Error("getting over an existing folder worked without --force")
	}
	if code, _, errOut := run("library", "get", "kenney-tiles", "--force", "--into", "assets/packs"); code != 0 {
		t.Fatalf("force: %d %s", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(game, "assets", "packs", "readme.txt")); err != nil {
		t.Fatal(err)
	}
}
