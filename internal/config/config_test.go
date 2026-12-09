package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSaveLoadRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "collab")
	t.Setenv("COLLAB_CONFIG_DIR", dir)

	in := &Config{Name: "Sam", ForgeUser: "sam", Token: "secret", Org: "studio"}
	if err := in.Save(); err != nil {
		t.Fatal(err)
	}
	out, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if *out != *in {
		t.Fatalf("loaded %+v, want %+v", out, in)
	}

	// no temp files left behind
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "config.json" {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("config dir holds %v, want only config.json", names)
	}
}

func TestSaveIsOwnerOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix permission bits do not apply on Windows")
	}
	dir := filepath.Join(t.TempDir(), "collab")
	t.Setenv("COLLAB_CONFIG_DIR", dir)

	// a config an older version wrote world-readable
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "config.json")
	if err := os.WriteFile(p, []byte(`{"token":"old"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := (&Config{Token: "new"}).Save(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("config.json mode = %o, want 600", perm)
	}

	// a fresh directory is created owner-only
	fresh := filepath.Join(t.TempDir(), "fresh")
	t.Setenv("COLLAB_CONFIG_DIR", fresh)
	if err := (&Config{Token: "x"}).Save(); err != nil {
		t.Fatal(err)
	}
	dinfo, err := os.Stat(fresh)
	if err != nil {
		t.Fatal(err)
	}
	if perm := dinfo.Mode().Perm(); perm != 0o700 {
		t.Errorf("config dir mode = %o, want 700", perm)
	}
}
