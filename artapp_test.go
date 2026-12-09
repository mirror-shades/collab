package main

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"collab/internal/art"
	"collab/internal/config"
)

func artApp(t *testing.T, f *fakeArtServer) (*App, string) {
	t.Helper()
	game, _ := setupAssetCmd(t, f) // fake server, signed in as sam
	return &App{cfg: &config.Config{GameDir: game, Name: "Sam"}}, game
}

// waitArt polls ArtList until the item leaves "drawing".
func waitArt(t *testing.T, a *App, id string) ArtItem {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		items, err := a.ArtList()
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range items {
			if it.ID == id && it.Status != "drawing" {
				return it
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s still drawing", id)
	return ArtItem{}
}

func TestArtTabPictureToGame(t *testing.T) {
	a, game := artApp(t, &fakeArtServer{})

	item, err := a.ArtGenerate(ArtRequest{Kind: "image", Description: "A small Knight!", Width: 32, NoBackground: true})
	if err != nil {
		t.Fatal(err)
	}
	if item.Name != "small_knight" || item.Status != "drawing" {
		t.Fatalf("item = %+v", item)
	}
	done := waitArt(t, a, item.ID)
	if done.Status != "ready" || len(done.Pics) != 1 || !strings.HasPrefix(done.Pics[0].URL, "data:image/png;base64,") {
		t.Fatalf("done = %+v", done)
	}

	// nothing lands in the game until it is added
	if _, err := os.Stat(filepath.Join(game, "assets")); err == nil {
		t.Fatal("generating wrote into the game")
	}

	where, err := a.ArtAdd(item.ID, "assets/art/items", "knight", false)
	if err != nil || where != "assets/art/items/knight.png" {
		t.Fatalf("add: %q %v", where, err)
	}
	if b, _ := os.ReadFile(filepath.Join(game, "assets", "art", "items", "knight.png")); string(b) != "knight" {
		t.Fatalf("knight.png = %q", b)
	}
	if _, err := a.ArtAdd(item.ID, "assets/art/items", "knight", false); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("second add: %v", err)
	}
	if _, err := a.ArtAdd(item.ID, "assets/art/items", "knight", true); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	for _, bad := range []string{"..", filepath.Dir(game), ".collab", ".godot/x"} {
		if _, err := a.ArtAdd(item.ID, bad, "knight", false); err == nil {
			t.Errorf("added into %q", bad)
		}
	}

	items, _ := a.ArtList()
	if len(items) != 1 || len(items[0].AddedTo) != 2 {
		t.Fatalf("list = %+v", items)
	}

	if err := a.ArtDiscard(item.ID); err != nil {
		t.Fatal(err)
	}
	if items, _ := a.ArtList(); len(items) != 0 {
		t.Fatalf("after discard: %+v", items)
	}
	if _, err := os.Stat(filepath.Join(game, "assets", "art", "items", "knight.png")); err != nil {
		t.Fatal("discarding removed the copy in the game")
	}
}

func TestArtTabCharacterAddsAFolder(t *testing.T) {
	f := &fakeArtServer{polls: 2, results: map[string]string{
		"character": `{"job":"job-character","status":"completed","images":[{"name":"north","png":"bm9ydGg="},{"name":"south","png":"c291dGg="}],"data":{"id":"char-1","rotation_urls":{"north":"https://x/n.png?t=1"}}}`,
	}}
	a, game := artApp(t, f)

	if _, err := a.ArtGenerate(ArtRequest{Kind: "character", Description: "a hero", Directions: 4}); err == nil {
		t.Fatal("4 directions without a starting picture was sent")
	}
	item, err := a.ArtGenerate(ArtRequest{Kind: "character", Name: "hero", Description: "a hero"})
	if err != nil {
		t.Fatal(err)
	}
	done := waitArt(t, a, item.ID)
	if done.Status != "ready" || len(done.Pics) != 2 || done.Pics[0].Name != "south.png" {
		t.Fatalf("done = %+v", done)
	}
	where, err := a.ArtAdd(item.ID, "assets/art/characters", "hero", false)
	if err != nil || where != "assets/art/characters/hero" {
		t.Fatalf("add: %q %v", where, err)
	}
	b, err := os.ReadFile(filepath.Join(game, "assets", "art", "characters", "hero", "asset.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "rotation_urls") || !strings.Contains(string(b), "char-1") {
		t.Fatalf("asset.json = %s", b)
	}
}

func TestArtTabPicksUpAJobAfterRestart(t *testing.T) {
	f := &fakeArtServer{results: map[string]string{
		"animate": `{"job":"job-animate","status":"completed","images":[{"name":"images-00","png":"MA=="},{"name":"images-01","png":"MQ=="}]}`,
	}}
	a, game := artApp(t, f)
	// collab closed while this was drawing
	item := ArtItem{ID: "20261209-120000-abcdef", Kind: "animate", Name: "walk", Description: "walk", Status: "drawing", Job: "job-animate", Started: time.Now()}
	if err := writeArtItem(game, item); err != nil {
		t.Fatal(err)
	}
	done := waitArt(t, a, item.ID)
	if done.Status != "ready" || len(done.Pics) != 2 || done.Pics[1].Name != "frame-01.png" {
		t.Fatalf("done = %+v", done)
	}
}

func TestArtTabFailureIsShown(t *testing.T) {
	a, _ := artApp(t, &fakeArtServer{status: 402})
	item, err := a.ArtGenerate(ArtRequest{Kind: "image", Description: "x"})
	if err != nil {
		t.Fatal(err)
	}
	done := waitArt(t, a, item.ID)
	if done.Status != "failed" || !strings.Contains(done.Error, "out of Pixel Lab credits") {
		t.Fatalf("done = %+v", done)
	}
	if _, err := a.ArtAdd(item.ID, "assets", "x", false); err == nil {
		t.Fatal("added a failed generation")
	}
}

func TestArtTabListsTheAssistantsArt(t *testing.T) {
	a, game := artApp(t, &fakeArtServer{})
	dir := filepath.Join(game, "assets", "generated", "images", "potion")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "image.png"), []byte("p"), 0o644)
	rec, _ := json.Marshal(art.Record{Kind: "image", Name: "potion", Description: "a red potion", By: "Ana"})
	os.WriteFile(filepath.Join(dir, "asset.json"), rec, 0o644)

	items, err := a.ArtList()
	if err != nil || len(items) != 1 {
		t.Fatalf("%+v %v", items, err)
	}
	it := items[0]
	if it.Status != "ingame" || it.Where != "assets/generated/images/potion" || it.By != "Ana" ||
		len(it.Pics) != 1 || it.Pics[0].Path != "assets/generated/images/potion/image.png" {
		t.Fatalf("item = %+v", it)
	}
}

func TestArtSlug(t *testing.T) {
	for in, want := range map[string]string{
		"A small Knight!":                      "small_knight",
		"the big red dragon with wings flying": "big_red_dragon_with",
		"!!!":                                  "art",
	} {
		if got := artSlug(in); got != want {
			t.Errorf("artSlug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestArtListIsNeverNull(t *testing.T) {
	a, _ := artApp(t, &fakeArtServer{})
	items, err := a.ArtList()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(items)
	if string(b) != "[]" {
		t.Fatalf("empty list is %s; the window needs []", b)
	}
}

// Editing a character sends all its views in one request and keeps their
// names; the original stays.
func TestArtTabEditKeepsNames(t *testing.T) {
	edited := base64.StdEncoding.EncodeToString(pngOf(t, 64, 64))
	f := &fakeArtServer{polls: 1, results: map[string]string{
		"character": `{"job":"job-character","status":"completed","images":[{"name":"north","png":"` + edited + `"},{"name":"south","png":"` + edited + `"}]}`,
		"edit":      `{"job":"job-edit","status":"completed","images":[{"name":"images-00","png":"` + edited + `"},{"name":"images-01","png":"` + edited + `"}],"data":{"images":[{"image":"images-00"}]}}`,
	}}
	a, _ := artApp(t, f)
	orig, err := a.ArtGenerate(ArtRequest{Kind: "character", Name: "hero", Description: "a hero"})
	if err != nil {
		t.Fatal(err)
	}
	waitArt(t, a, orig.ID)

	if _, err := a.ArtEdit(orig.ID, "  ", ""); err == nil {
		t.Fatal("an empty change was sent")
	}
	item, err := a.ArtEdit(orig.ID, "make the cape blue", "")
	if err != nil {
		t.Fatal(err)
	}
	if item.Kind != "character" || item.Name != "hero-edit" || item.EditOf != "hero" {
		t.Fatalf("item = %+v", item)
	}
	done := waitArt(t, a, item.ID)
	if done.Status != "ready" || len(done.Pics) != 2 || done.Pics[0].Name != "south.png" || done.Pics[1].Name != "north.png" {
		t.Fatalf("done = %+v", done)
	}
	body := f.bodies[len(f.bodies)-1]
	if f.requests[len(f.requests)-1] != "edit" || body["description"] != "make the cape blue" || len(body["images"].([]any)) != 2 {
		t.Fatalf("request %s %v", f.requests, body)
	}
	if again := waitArt(t, a, orig.ID); again.Status != "ready" || again.Name != "hero" {
		t.Fatalf("original = %+v", again)
	}
}

// A sound effect is made, played from the tab, and added as one file.
func TestArtTabSoundToGame(t *testing.T) {
	wav := base64.StdEncoding.EncodeToString([]byte("RIFF....WAVE"))
	f := &fakeArtServer{polls: 1, results: map[string]string{
		"sound": `{"job":"job-sound","status":"completed","images":[{"name":"sound","png":"` + wav + `","ext":"wav"}]}`,
	}}
	a, game := artApp(t, f)

	if _, err := a.ArtGenerate(ArtRequest{Kind: "voice"}); err == nil || !strings.Contains(err.Error(), "line") {
		t.Fatalf("empty voice line: %v", err)
	}
	item, err := a.ArtGenerate(ArtRequest{Kind: "sound", Description: "coin pickup"})
	if err != nil {
		t.Fatal(err)
	}
	done := waitArt(t, a, item.ID)
	if body := f.bodies[len(f.bodies)-1]; body["seconds"] != float64(2) {
		t.Errorf("request: %v", body)
	}
	if done.Status != "ready" || len(done.Pics) != 1 || done.Pics[0].Name != "coin_pickup.wav" || !done.Pics[0].Audio || done.Pics[0].URL != "" {
		t.Fatalf("done = %+v", done)
	}
	url, err := a.ArtSound(done.Pics[0].Path)
	if err != nil || url != "data:audio/wav;base64,"+wav {
		t.Fatalf("play: %q %v", url, err)
	}
	if _, err := a.ArtSound(filepath.Join(t.TempDir(), "x.wav")); err == nil {
		t.Error("played a file outside the game")
	}
	if _, err := a.ArtEdit(item.ID, "louder", ""); err == nil {
		t.Error("edited a sound")
	}
	where, err := a.ArtAdd(item.ID, "assets/audio/sfx", "coin", false)
	if err != nil || where != "assets/audio/sfx/coin.wav" {
		t.Fatalf("add: %q %v", where, err)
	}
	if b, err := os.ReadFile(filepath.Join(game, "assets", "audio", "sfx", "coin.wav")); err != nil || string(b) != "RIFF....WAVE" {
		t.Fatalf("file: %q %v", b, err)
	}
}
