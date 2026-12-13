package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A draft can be shared with the studio, picked from the library into
// another game, and removed again: from the window and the assistant.
func TestLibrarySharePickAndCommands(t *testing.T) {
	f := &fakeArtServer{}
	a, game := artApp(t, f)
	item, err := a.ArtGenerate(ArtRequest{Kind: "image", Name: "knight", Description: "a small knight", Width: 32})
	if err != nil {
		t.Fatal(err)
	}
	waitArt(t, a, item.ID)

	shared, err := a.LibraryPublish(item.ID)
	if err != nil || shared.ID == "" || shared.Name != "knight" || shared.Kind != "image" {
		t.Fatalf("publish: %+v %v", shared, err)
	}
	list, err := a.LibraryList("", "")
	if err != nil || len(list) != 1 || len(list[0].Thumb) == 0 || list[0].Files[0].Data != nil {
		t.Fatalf("list: %+v %v", list, err)
	}
	if _, err := a.LibraryPublish(item.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := a.LibraryList("", ""); len(list) != 2 {
		t.Fatalf("published twice: %d", len(list))
	}
	for _, c := range []struct {
		q, kind string
		want    int
	}{{"knight", "", 2}, {"", "sound", 0}, {"", "image", 2}, {"zzz", "", 0}} {
		if list, err := a.LibraryList(c.q, c.kind); err != nil || len(list) != c.want {
			t.Errorf("LibraryList(%q, %q) = %d, %v; want %d", c.q, c.kind, len(list), err, c.want)
		}
	}

	one, err := a.LibraryShow(shared.ID)
	if err != nil || len(one.Files) != 1 || string(one.Files[0].Data) != "knight" {
		t.Fatalf("show: %+v %v", one, err)
	}

	where, err := a.LibraryAdd(shared.ID, "assets/art/items", "hero", false)
	if err != nil || where != "assets/art/items/hero.png" {
		t.Fatalf("add: %q %v", where, err)
	}
	if b, err := os.ReadFile(filepath.Join(game, "assets", "art", "items", "hero.png")); err != nil || string(b) != "knight" {
		t.Fatalf("file: %q %v", b, err)
	}
	if _, err := a.LibraryAdd(shared.ID, "assets/art/items", "hero", false); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("second add: %v", err)
	}
	for _, bad := range []string{"..", filepath.Dir(game), ".collab"} {
		if _, err := a.LibraryAdd(shared.ID, bad, "hero", false); err == nil {
			t.Errorf("added into %q", bad)
		}
	}

	// the assistant sees and uses the same library
	code, out, e := runAgent(t, "", "asset", "library", "list")
	if code != 0 || !strings.Contains(out, shared.ID) || !strings.Contains(out, "knight") {
		t.Fatalf("library list: %d %q %q", code, out, e)
	}
	code, out, e = runAgent(t, "", "asset", "library", "list", "--kind", "sound")
	if code != 0 || strings.Contains(out, shared.ID) {
		t.Fatalf("library list --kind sound: %d %q %q", code, out, e)
	}
	code, out, e = runAgent(t, "", "asset", "library", "show", shared.ID, "--json")
	if code != 0 || !strings.Contains(out, `"name": "knight"`) || strings.Contains(out, `"data"`) {
		t.Fatalf("library show: %d %q %q", code, out, e)
	}
	code, out, e = runAgent(t, "", "asset", "library", "add", shared.ID, "assets/art", "hero2")
	if code != 0 || !strings.Contains(out, "assets/art/hero2.png") {
		t.Fatalf("library add: %d %q %q", code, out, e)
	}
	code, out, e = runAgent(t, "", "asset", "library", "publish", item.ID, "--name", "knight2")
	if code != 0 || !strings.Contains(out, "Shared with the studio") {
		t.Fatalf("library publish: %d %q %q", code, out, e)
	}

	if err := a.LibraryRemove(shared.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := a.LibraryList("", ""); len(list) != 2 {
		t.Fatalf("after remove: %d", len(list))
	}
	if code, _, e := runAgent(t, "", "asset", "library", "remove", shared.ID); code == 0 {
		t.Fatalf("removed it twice: %s", e)
	}
}
