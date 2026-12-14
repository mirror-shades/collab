package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"collab/internal/packs"
)

func TestPacksCommands(t *testing.T) {
	f := newFakePackServer()
	url := f.start(t)
	game := t.TempDir()
	if err := os.WriteFile(filepath.Join(game, "project.godot"), []byte("; game"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldServer, oldGame := assetServer, assetGameDir
	assetServer = func() (string, string, string) { return url, "tok-sam", "Sam" }
	assetGameDir = func() (string, error) { return game, nil }
	t.Cleanup(func() { assetServer, assetGameDir = oldServer, oldGame })

	run := func(args ...string) (int, string, string) {
		var out, errOut bytes.Buffer
		code := runAssetCommand(args, &out, &errOut)
		return code, out.String(), errOut.String()
	}

	code, out, errOut := run("packs")
	if code != 0 || !strings.Contains(out, "kenney-dungeon") || !strings.Contains(out, "Tiny Dungeon") {
		t.Fatalf("list: %d %q %q", code, out, errOut)
	}
	code, out, _ = run("packs", "spaceship")
	if code != 0 || !strings.Contains(out, "No third-party asset packs match") {
		t.Fatalf("search miss: %d %q", code, out)
	}
	code, out, _ = run("packs", "--tag", "dungeon")
	if code != 0 || !strings.Contains(out, "kenney-dungeon") {
		t.Fatalf("tag: %d %q", code, out)
	}

	code, out, errOut = run("packs", "--json")
	var listed []packs.Pack
	if code != 0 || json.Unmarshal([]byte(out), &listed) != nil || len(listed) != 1 || listed[0].ID != "kenney-dungeon" {
		t.Fatalf("list json: %d %q %q", code, out, errOut)
	}

	code, out, errOut = run("packs", "show", "kenney-dungeon")
	if code != 0 || !strings.Contains(out, "tiles/grass.png") || !strings.Contains(out, "CC0-1.0") || !strings.Contains(out, "Kenney") {
		t.Fatalf("show: %d %q %q", code, out, errOut)
	}
	code, out, _ = run("packs", "show", "kenney-dungeon", "--json")
	var one packs.Pack
	if code != 0 || json.Unmarshal([]byte(out), &one) != nil || len(one.Files) != 2 {
		t.Fatalf("show json: %d %q", code, out)
	}
	if code, _, errOut := run("packs", "show", "nope"); code != 1 || !strings.Contains(errOut, "no such asset pack") {
		t.Fatalf("missing show: %d %q", code, errOut)
	}

	code, out, errOut = run("packs", "add", "kenney-dungeon", "--into", "assets/art/tiles", "--name", "dungeon")
	if code != 0 || !strings.Contains(out, "assets/art/tiles/dungeon") {
		t.Fatalf("add: %d %q %q", code, out, errOut)
	}
	if b, err := os.ReadFile(filepath.Join(game, "assets", "art", "tiles", "dungeon", "tiles", "grass.png")); err != nil || string(b) != "grass" {
		t.Fatalf("added file: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(game, "CREDITS.md")); err != nil {
		t.Fatalf("CREDITS.md: %v", err)
	}
	if code, _, _ := run("packs", "add", "kenney-dungeon", "--into", "assets/art/tiles", "--name", "dungeon"); code == 0 {
		t.Fatal("adding over an existing folder worked without --force")
	}
	if code, _, errOut := run("packs", "add", "kenney-dungeon", "--into", "assets/art/tiles", "--name", "dungeon", "--force"); code != 0 {
		t.Fatalf("force: %d %q", code, errOut)
	}

	// no subcommand with --json still lists; a server without the routes is exit 2
	code, out, _ = run("packs", "--json")
	if code != 0 || !strings.HasPrefix(strings.TrimSpace(out), "[") {
		t.Fatalf("bare json: %d %q", code, out)
	}
	off := httptest.NewServer(http.NotFoundHandler())
	defer off.Close()
	assetServer = func() (string, string, string) { return off.URL, "tok-sam", "Sam" }
	if code, _, errOut := run("packs"); code != 2 || !strings.Contains(errOut, "no third-party asset packs") {
		t.Fatalf("server without packs: %d %q", code, errOut)
	}
}
