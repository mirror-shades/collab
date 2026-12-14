package main

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func inspectTestZip(t *testing.T) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"root/a.png":       "art",
		"root/LICENSE.txt": "license",
		"root/a.svg":       "<svg/>",
		"preview.png":      "PREV",
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(t.TempDir(), "Kenney Platformer.zip")
	if err := os.WriteFile(name, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestInspectPack(t *testing.T) {
	name := inspectTestZip(t)
	pack, err := inspectPack(name, inspectOptions{
		Kind: "tiles", Author: "Kenney", License: "CC0-1.0",
		Source: "https://kenney.nl/assets/x", Archive: "https://example.com/x.zip",
		Prefix: "root/", Tags: "tiles, top-down",
	})
	if err != nil {
		t.Fatal(err)
	}
	if pack.ID != "kenney-platformer" || pack.SHA256 == "" || len(pack.SHA256) != 64 {
		t.Fatalf("pack = %+v", pack)
	}
	if len(pack.Files) != 2 || pack.Files[0].Path != "LICENSE.txt" || pack.Files[1].Path != "a.png" {
		t.Fatalf("files = %+v", pack.Files)
	}
	if pack.ArchivePrefix != "root/" || pack.FileCount != 2 || pack.Bytes != 10 {
		t.Fatalf("pack = %+v", pack)
	}
	if string(pack.Thumb) != "art" {
		t.Fatalf("thumb = %q", pack.Thumb)
	}
	if strings.Join(pack.Tags, ",") != "tiles,top-down" {
		t.Fatalf("tags = %v", pack.Tags)
	}

	pack, err = inspectPack(name, inspectOptions{Prefix: "root/", PreviewEntry: "preview.png"})
	if err != nil {
		t.Fatal(err)
	}
	if string(pack.Thumb) != "PREV" {
		t.Fatalf("preview-entry thumb = %q", pack.Thumb)
	}

	if _, err := inspectPack(name, inspectOptions{Prefix: "nope/"}); err == nil || !strings.Contains(err.Error(), "no files under") {
		t.Fatalf("bad prefix = %v", err)
	}
}

func TestInspectSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Kenney Platformer.zip": "kenney-platformer",
		"Tiny_Dungeon.zip":      "tiny-dungeon",
		"1-Bit Pack.ZIP":        "1-bit-pack",
	} {
		if got := inspectSlug(in); got != want {
			t.Errorf("inspectSlug(%q) = %q, want %q", in, got, want)
		}
	}
}
