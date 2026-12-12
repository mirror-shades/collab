package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func testPackSource(t *testing.T) string {
	t.Helper()
	src := t.TempDir()
	writeFile(t, filepath.Join(src, "tiles", "grass.png"), "grass")
	writeFile(t, filepath.Join(src, "readme.txt"), "hello")
	return src
}

func openTestLibrary(t *testing.T) *Library {
	t.Helper()
	l, err := OpenLibrary(filepath.Join(t.TempDir(), "library"), fakeAuth{"tok": "sam"})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestLibraryPacks(t *testing.T) {
	l := openTestLibrary(t)
	src := testPackSource(t)
	pack := Pack{
		ID: "kenney-tiles", Name: "Kenney Tiles", Author: "Kenney", License: "CC0-1.0",
		Source: "https://kenney.nl", Description: "grass and stone tiles", Tags: []string{"tiles", "top-down"},
	}
	if err := l.AddPack(src, pack, false); err != nil {
		t.Fatal(err)
	}

	if got := l.List("", ""); len(got) != 1 || got[0].ID != pack.ID || got[0].FileCount != 2 || got[0].Bytes != 10 {
		t.Fatalf("List = %+v", got)
	}
	if got := l.List("stone", "tiles"); len(got) != 1 {
		t.Fatalf("search found %+v", got)
	}
	if got := l.List("", "sound"); len(got) != 0 {
		t.Fatalf("tag filter found %+v", got)
	}

	p, ok := l.Get(pack.ID)
	if !ok || len(p.Files) != 2 || p.Files[0].Path != "readme.txt" || p.Files[1].Path != "tiles/grass.png" {
		t.Fatalf("Get = %+v, %v", p, ok)
	}

	f, info, err := l.OpenFile(pack.ID, "tiles/grass.png")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(f)
	f.Close()
	if string(b) != "grass" || info.Size() != 5 {
		t.Fatalf("file = %q (%d)", b, info.Size())
	}

	for _, bad := range []string{"", ".", "pack.json", "../pack.json", "tiles/../../x", "/etc/passwd"} {
		if _, _, err := l.OpenFile(pack.ID, bad); err == nil {
			t.Errorf("OpenFile(%q) worked", bad)
		}
	}

	if err := l.AddPack(src, pack, false); err == nil {
		t.Error("adding the same id twice worked without replace")
	}
	writeFile(t, filepath.Join(src, "readme.txt"), "changed")
	if err := l.AddPack(src, pack, true); err != nil {
		t.Fatal(err)
	}
	f, _, err = l.OpenFile(pack.ID, "readme.txt")
	if err != nil {
		t.Fatal(err)
	}
	b, _ = io.ReadAll(f)
	f.Close()
	if string(b) != "changed" {
		t.Fatalf("after replace readme = %q", b)
	}

	if err := l.RemovePack(pack.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := l.Get(pack.ID); ok {
		t.Error("removed pack is still there")
	}
	if err := l.RemovePack(pack.ID); err == nil {
		t.Error("removing a missing pack worked")
	}
}

func TestLibraryRoutes(t *testing.T) {
	l := openTestLibrary(t)
	src := testPackSource(t)
	if err := l.AddPack(src, Pack{ID: "kenney-tiles", Name: "Kenney Tiles", License: "CC0-1.0", Description: "grass tiles"}, false); err != nil {
		t.Fatal(err)
	}
	s := New(nil, nil, Config{}, nil)
	s.Library = l
	h := s.Handler()

	do := func(path, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if token != "" {
			req.Header.Set("Authorization", "token "+token)
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}

	if rr := do("/api/library", ""); rr.Code != http.StatusUnauthorized {
		t.Fatalf("without a token: %d", rr.Code)
	}

	rr := do("/api/library", "tok")
	var list struct {
		Packs []Pack `json:"packs"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &list); err != nil || rr.Code != http.StatusOK || len(list.Packs) != 1 {
		t.Fatalf("list: %d %s", rr.Code, rr.Body)
	}
	if list.Packs[0].Files != nil {
		t.Error("the index includes file lists")
	}

	rr = do("/api/library/kenney-tiles", "tok")
	var p Pack
	if err := json.Unmarshal(rr.Body.Bytes(), &p); err != nil || len(p.Files) != 2 {
		t.Fatalf("pack: %d %s", rr.Code, rr.Body)
	}

	rr = do("/api/library/kenney-tiles/files/tiles/grass.png", "tok")
	if rr.Code != http.StatusOK || rr.Body.String() != "grass" {
		t.Fatalf("file: %d %q", rr.Code, rr.Body)
	}

	if rr := do("/api/library/nope", "tok"); rr.Code != http.StatusNotFound {
		t.Fatalf("missing pack: %d", rr.Code)
	}
	// an escaped .. reaches the handler as a path value; it must not escape
	if rr := do("/api/library/kenney-tiles/files/%2e%2e%2f%2e%2e%2fpack.json", "tok"); rr.Code != http.StatusNotFound {
		t.Fatalf("traversal: %d %q", rr.Code, rr.Body)
	}
}
