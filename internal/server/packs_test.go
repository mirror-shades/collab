package server

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
)

func makePackZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(files[name])); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func shaOf(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

type packArchive struct {
	data      []byte
	status    int
	downloads atomic.Int64
	srv       *httptest.Server
}

func (a *packArchive) start(t *testing.T) string {
	t.Helper()
	a.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.downloads.Add(1)
		if a.status != 0 {
			w.WriteHeader(a.status)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Write(a.data)
	}))
	t.Cleanup(a.srv.Close)
	return a.srv.URL
}

func openTestPacks(t *testing.T) *Packs {
	t.Helper()
	p, err := OpenPacks(fakeAuth{"tok": "sam"}, filepath.Join(t.TempDir(), "packs"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func testCatalog(t *testing.T, archive, sha string) Pack {
	t.Helper()
	return Pack{
		ID: "kenney-tiles", Name: "Kenney Tiles", Kind: "tiles",
		Author: "Kenney", License: "CC0-1.0",
		Source:  "https://kenney.nl/assets/tiny-dungeon",
		Archive: archive, SHA256: sha, ArchivePrefix: "kenney_tiles/",
		Description: "grass and stone tiles", Tags: []string{"Tiles", "top-down", "tiles"},
		Files: []PackFile{
			{Path: "tiles/grass.png", Size: 5},
			{Path: "LICENSE.txt", Size: 7},
		},
		Thumb: []byte("PNG"),
	}
}

func testZipFiles() map[string]string {
	return map[string]string{
		"kenney_tiles/tiles/grass.png": "grass",
		"kenney_tiles/LICENSE.txt":     "license",
		"kenney_tiles/vector/a.svg":    "<svg/>", // not in the catalog
	}
}

func TestPacksCatalogAndCache(t *testing.T) {
	packs := openTestPacks(t)
	archive := &packArchive{data: makePackZip(t, testZipFiles())}
	url := archive.start(t)
	pack := testCatalog(t, url, shaOf(archive.data))
	if err := packs.AddCatalog(pack, false); err != nil {
		t.Fatal(err)
	}

	version := packs.Version()
	if len(version) != 16 {
		t.Fatalf("version = %q", version)
	}
	got := packs.List("", "")
	if len(got) != 1 || got[0].ID != pack.ID || got[0].FileCount != 2 || got[0].Bytes != 12 {
		t.Fatalf("List = %+v", got)
	}
	if got[0].Files != nil {
		t.Error("the index includes file lists")
	}
	if string(got[0].Thumb) != "PNG" {
		t.Errorf("thumb = %q", got[0].Thumb)
	}
	if got[0].License != "CC0-1.0" {
		t.Errorf("license = %q", got[0].License)
	}
	if found := packs.List("stone", "tiles"); len(found) != 1 {
		t.Fatalf("search found %+v", found)
	}
	if found := packs.List("", "sound"); len(found) != 0 {
		t.Fatalf("tag filter found %+v", found)
	}

	one, ok := packs.Get(pack.ID)
	if !ok || len(one.Files) != 2 || one.Files[0].Path != "tiles/grass.png" {
		t.Fatalf("Get = %+v, %v", one, ok)
	}
	if packs.Cached(pack.ID) {
		t.Fatal("cached before anyone asked for a file")
	}

	f, info, err := packs.OpenFile(pack.ID, "tiles/grass.png")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(f)
	f.Close()
	if string(b) != "grass" || info.Size() != 5 {
		t.Fatalf("file = %q (%d)", b, info.Size())
	}
	if n := archive.downloads.Load(); n != 1 {
		t.Fatalf("downloads = %d, want 1", n)
	}
	if !packs.Cached(pack.ID) {
		t.Fatal("not cached after the first file")
	}
	if _, err := os.Stat(filepath.Join(packs.cacheDir(pack.ID), "vector", "a.svg")); err == nil {
		t.Fatal("a file outside the catalog was extracted")
	}

	// the second file comes from the cache
	if f, _, err := packs.OpenFile(pack.ID, "LICENSE.txt"); err != nil {
		t.Fatal(err)
	} else {
		f.Close()
	}
	if n := archive.downloads.Load(); n != 1 {
		t.Fatalf("downloads = %d after a cached file, want 1", n)
	}

	for _, bad := range []string{"", ".", "pack.json", "../pack.json", "tiles/../../x", "/etc/passwd", "C:/x", "tiles/grass.png/../x"} {
		if _, _, err := packs.OpenFile(pack.ID, bad); err == nil {
			t.Errorf("OpenFile(%q) worked", bad)
		}
	}
	if _, _, err := packs.OpenFile(pack.ID, "vector/a.svg"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("an uncatalogued file = %v", err)
	}

	if err := packs.AddCatalog(pack, false); err == nil {
		t.Error("adding the same id twice worked without replace")
	}

	// a new archive drops the old cache and is fetched again
	archive.data = makePackZip(t, map[string]string{
		"kenney_tiles/tiles/grass.png": "grassy",
		"kenney_tiles/LICENSE.txt":     "license",
	})
	archive.downloads.Store(0)
	changed := pack
	changed.SHA256 = shaOf(archive.data)
	changed.Files = []PackFile{
		{Path: "tiles/grass.png", Size: 6},
		{Path: "LICENSE.txt", Size: 7},
	}
	if err := packs.AddCatalog(changed, true); err != nil {
		t.Fatal(err)
	}
	if packs.Cached(pack.ID) {
		t.Fatal("the old cache survived a new archive")
	}
	f, _, err = packs.OpenFile(pack.ID, "tiles/grass.png")
	if err != nil {
		t.Fatal(err)
	}
	b, _ = io.ReadAll(f)
	f.Close()
	if string(b) != "grassy" {
		t.Fatalf("after replace = %q", b)
	}
	if after := packs.Version(); after == version {
		t.Error("version did not change after a replace")
	}

	if err := packs.RemovePack(pack.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := packs.Get(pack.ID); ok {
		t.Error("removed pack is still there")
	}
	if _, err := os.Stat(packs.cacheDir(pack.ID)); err == nil {
		t.Error("the cache survived the removal")
	}
	if err := packs.RemovePack(pack.ID); err == nil {
		t.Error("removing a missing pack worked")
	}
}

func TestPacksRequirements(t *testing.T) {
	packs := openTestPacks(t)
	base := testCatalog(t, "https://example.com/pack.zip", strings.Repeat("a", 64))
	tests := []struct {
		name  string
		edit  func(*Pack)
		wants string
	}{
		{"no name", func(p *Pack) { p.Name = " " }, "needs a name"},
		{"no author", func(p *Pack) { p.Author = "" }, "needs an author"},
		{"no source", func(p *Pack) { p.Source = "" }, "needs a source link"},
		{"not a source link", func(p *Pack) { p.Source = "kenney.nl" }, "http(s) link"},
		{"no archive", func(p *Pack) { p.Archive = "" }, "needs an archive link"},
		{"not an archive link", func(p *Pack) { p.Archive = "ftp://example.com/x.zip" }, "http(s) link"},
		{"bad sha", func(p *Pack) { p.SHA256 = "xyz" }, "64 hex"},
		{"bad kind", func(p *Pack) { p.Kind = "fonts" }, "kind should be one of"},
		{"bad id", func(p *Pack) { p.ID = "Kenney Tiles" }, "lowercase letters"},
		{"license missing", func(p *Pack) { p.License = "CC-BY-SA-4.0" }, "not one of"},
		{"no files", func(p *Pack) { p.Files = nil }, "at least one file"},
		{"escape", func(p *Pack) { p.Files[0].Path = "../x.png" }, "plain file name"},
		{"not allowed", func(p *Pack) { p.Files[0].Path = "a.svg" }, "holds .png"},
		{"duplicate", func(p *Pack) { p.Files[1].Path = p.Files[0].Path }, "two files"},
		{"bad prefix", func(p *Pack) { p.ArchivePrefix = "../root/" }, "plain folder"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pack := base
			pack.Files = append([]PackFile{}, base.Files...) // each case edits its own copy
			tt.edit(&pack)
			err := packs.AddCatalog(pack, false)
			if err == nil {
				t.Fatalf("%s was accepted", tt.name)
			}
			if !strings.Contains(err.Error(), tt.wants) {
				t.Fatalf("%s: error %q does not mention %q", tt.name, err, tt.wants)
			}
		})
	}
	if got := packs.List("", ""); len(got) != 0 {
		t.Fatalf("refused packs were added: %+v", got)
	}
}

func TestPacksSourceProblems(t *testing.T) {
	packs := openTestPacks(t)
	files := map[string]string{"root/a.png": "a"}

	t.Run("hash changed", func(t *testing.T) {
		archive := &packArchive{data: makePackZip(t, files)}
		url := archive.start(t)
		pack := testCatalog(t, url, strings.Repeat("0", 64))
		pack.Files = []PackFile{{Path: "a.png", Size: 1}}
		pack.ArchivePrefix = "root/"
		if err := packs.AddCatalog(pack, false); err != nil {
			t.Fatal(err)
		}
		if _, _, err := packs.OpenFile(pack.ID, "a.png"); err == nil || !strings.Contains(err.Error(), "has changed") {
			t.Fatalf("hash mismatch = %v", err)
		}
	})

	t.Run("link is gone", func(t *testing.T) {
		archive := &packArchive{data: makePackZip(t, files), status: http.StatusNotFound}
		url := archive.start(t)
		pack := testCatalog(t, url, shaOf(archive.data))
		pack.ID = "gone"
		pack.Files = []PackFile{{Path: "a.png", Size: 1}}
		pack.ArchivePrefix = "root/"
		if err := packs.AddCatalog(pack, false); err != nil {
			t.Fatal(err)
		}
		if _, _, err := packs.OpenFile(pack.ID, "a.png"); err == nil || !strings.Contains(err.Error(), "answered") {
			t.Fatalf("missing link = %v", err)
		}
	})

	t.Run("file missing from archive", func(t *testing.T) {
		archive := &packArchive{data: makePackZip(t, files)}
		url := archive.start(t)
		pack := testCatalog(t, url, shaOf(archive.data))
		pack.ID = "missing"
		pack.Files = []PackFile{{Path: "a.png", Size: 1}, {Path: "b.png", Size: 1}}
		pack.ArchivePrefix = "root/"
		if err := packs.AddCatalog(pack, false); err != nil {
			t.Fatal(err)
		}
		if _, _, err := packs.OpenFile(pack.ID, "a.png"); err == nil || !strings.Contains(err.Error(), "does not contain") {
			t.Fatalf("missing file = %v", err)
		}
	})

	t.Run("wrong size", func(t *testing.T) {
		archive := &packArchive{data: makePackZip(t, files)}
		url := archive.start(t)
		pack := testCatalog(t, url, shaOf(archive.data))
		pack.ID = "size"
		pack.Files = []PackFile{{Path: "a.png", Size: 99}}
		pack.ArchivePrefix = "root/"
		if err := packs.AddCatalog(pack, false); err != nil {
			t.Fatal(err)
		}
		if _, _, err := packs.OpenFile(pack.ID, "a.png"); err == nil || !strings.Contains(err.Error(), "different size") {
			t.Fatalf("wrong size = %v", err)
		}
	})
}

func TestPacksWarm(t *testing.T) {
	packs := openTestPacks(t)
	archive := &packArchive{data: makePackZip(t, testZipFiles())}
	pack := testCatalog(t, archive.start(t), shaOf(archive.data))
	if err := packs.AddCatalog(pack, false); err != nil {
		t.Fatal(err)
	}
	if packs.Cached(pack.ID) {
		t.Fatal("cached before warming")
	}
	got, err := packs.Warm(pack.ID)
	if err != nil || got.ID != pack.ID {
		t.Fatalf("warm: %+v %v", got, err)
	}
	if !packs.Cached(pack.ID) {
		t.Fatal("not cached after warming")
	}
	if n := archive.downloads.Load(); n != 1 {
		t.Fatalf("downloads = %d, want 1", n)
	}
	if _, err := packs.Warm("nope"); err == nil {
		t.Error("warming a missing pack worked")
	}
}

func TestPacksRoutes(t *testing.T) {
	packs := openTestPacks(t)
	archive := &packArchive{data: makePackZip(t, testZipFiles())}
	pack := testCatalog(t, archive.start(t), shaOf(archive.data))
	if err := packs.AddCatalog(pack, false); err != nil {
		t.Fatal(err)
	}
	s := New(nil, nil, Config{}, nil)
	s.Packs = packs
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

	if rr := do("/api/packs", ""); rr.Code != http.StatusUnauthorized {
		t.Fatalf("without a token: %d", rr.Code)
	}

	rr := do("/api/packs", "tok")
	var list struct {
		Version string `json:"version"`
		Packs   []Pack `json:"packs"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &list); err != nil || rr.Code != http.StatusOK || len(list.Packs) != 1 {
		t.Fatalf("list: %d %s", rr.Code, rr.Body)
	}
	if list.Version == "" || list.Packs[0].Files != nil {
		t.Errorf("list = %+v", list)
	}

	rr = do("/api/packs/kenney-tiles", "tok")
	var one Pack
	if err := json.Unmarshal(rr.Body.Bytes(), &one); err != nil || len(one.Files) != 2 {
		t.Fatalf("pack: %d %s", rr.Code, rr.Body)
	}

	rr = do("/api/packs?since="+list.Version, "tok")
	var same struct {
		Version   string `json:"version"`
		Unchanged bool   `json:"unchanged"`
		Packs     []Pack `json:"packs"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &same); err != nil || !same.Unchanged || len(same.Packs) != 0 {
		t.Fatalf("since current: %d %s", rr.Code, rr.Body)
	}

	rr = do("/api/packs/kenney-tiles/files/tiles/grass.png", "tok")
	if rr.Code != http.StatusOK || rr.Body.String() != "grass" {
		t.Fatalf("file: %d %q", rr.Code, rr.Body)
	}
	if rr := do("/api/packs/kenney-tiles/files/tiles/grass.png", "tok"); rr.Code != http.StatusOK {
		t.Fatalf("cached file: %d", rr.Code)
	}

	if rr := do("/api/packs/nope", "tok"); rr.Code != http.StatusNotFound {
		t.Fatalf("missing pack: %d", rr.Code)
	}
	if rr := do("/api/packs/kenney-tiles/files/%2e%2e%2f%2e%2e%2fpack.json", "tok"); rr.Code != http.StatusNotFound {
		t.Fatalf("traversal: %d %q", rr.Code, rr.Body)
	}
}
