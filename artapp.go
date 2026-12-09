package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"collab/internal/art"
	"collab/internal/fal"
)

// The Art tab: make pixel art with the studio's Pixel Lab account, look
// at it, and copy the pieces you want into the game.
//
// Each generation is kept in the game's .collab/art/<id>/ (never
// committed) until you add it: item.json says what was asked and how it
// went, files/ holds the PNGs and their asset.json. Work that takes
// minutes runs in the background; item.json keeps the job id, so a job
// still running when collab closes is picked up again on the next start.

// ArtRequest is the Art tab's form.
type ArtRequest struct {
	Kind        string `json:"kind"` // image, character, animate, tileset
	Name        string `json:"name"`
	Description string `json:"description"`
	// image
	Width        int  `json:"width"`
	Height       int  `json:"height"`
	NoBackground bool `json:"noBackground"`
	Best         bool `json:"best"`
	// character
	Size       int `json:"size"`
	Directions int `json:"directions"`
	// character (look) and animate (first frame): a file, absolute or
	// inside the game
	Reference string `json:"reference"`
	// animate
	Frames int `json:"frames"`
	// tileset
	Lower      string `json:"lower"`
	Upper      string `json:"upper"`
	Transition string `json:"transition"`
	Tile       int    `json:"tile"`
	// image, character, tileset
	View string `json:"view"`
	// sound, music
	Seconds float64 `json:"seconds"`
	// music
	Vocals bool `json:"vocals"`
	// voice: who says it, how fast
	Voice string  `json:"voice"`
	Speed float64 `json:"speed"`
}

// ArtPic is one picture of an ArtItem.
type ArtPic struct {
	Name  string `json:"name"`            // file name
	Path  string `json:"path"`            // where it is: inside the game, or the staging copy
	URL   string `json:"url"`             // data: URL for the window; empty for sound (ArtSound)
	Audio bool   `json:"audio,omitempty"` // a sound file, not a picture
}

// ArtItem is one generation, or a piece of generated art already in the
// game (made by the assistant, or added earlier).
type ArtItem struct {
	ID          string         `json:"id"`
	Kind        string         `json:"kind"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Settings    map[string]any `json:"settings,omitempty"`
	Status      string         `json:"status"` // drawing, ready, failed, ingame
	Error       string         `json:"error,omitempty"`
	Job         string         `json:"job,omitempty"`
	Started     time.Time      `json:"started"`
	AddedTo     []string       `json:"addedTo,omitempty"` // where it was copied into the game
	By          string         `json:"by,omitempty"`
	Pics        []ArtPic       `json:"pics,omitempty"`
	Where       string         `json:"where,omitempty"` // ingame: its folder in the game
	// an edit: the piece it changed (Description is the change) and the
	// names its pictures keep
	EditOf string   `json:"editOf,omitempty"`
	Names  []string `json:"names,omitempty"`
}

const artChanged = "art:changed" // the event the tab listens for

// artWork tracks the generations running in this process.
type artWork struct {
	mu      sync.Mutex
	running map[string]context.CancelFunc // id -> stop
}

var artJobs = &artWork{running: map[string]context.CancelFunc{}}

func artStaging(game string) string { return filepath.Join(game, ".collab", "art") }

func (a *App) artGame() (string, error) {
	g := a.snapshot().GameDir
	if g == "" {
		return "", fmt.Errorf("open a game first")
	}
	return g, nil
}

func (a *App) artClient() (*art.Client, error) {
	server, token, _ := assetServer()
	return art.NewClient(server, token)
}

func (a *App) artNotify() {
	if a.ctx != nil {
		wruntime.EventsEmit(a.ctx, artChanged)
	}
}

// ArtFeatures says what the studio server can make.
type ArtFeatures struct {
	Art    bool     `json:"art"`    // pictures, characters, animations, tilesets
	Sound  bool     `json:"sound"`  // sound effects, music, voices
	Voices []string `json:"voices"` // for the voice form
}

// ArtFeatures asks the studio server what it can make.
func (a *App) ArtFeatures() (ArtFeatures, error) {
	f := ArtFeatures{Voices: fal.Voices}
	c, err := a.artClient()
	if err != nil {
		return f, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	f.Art, f.Sound, err = c.Features(ctx)
	return f, err
}

// ArtSound returns a sound file of the tab's as a data: URL to play.
// path is an ArtPic's: inside the game, or in its .collab/art staging.
func (a *App) ArtSound(path string) (string, error) {
	game, err := a.artGame()
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(game, filepath.FromSlash(path))
	}
	if !art.Inside(game, path) {
		return "", fmt.Errorf("that file is outside the game")
	}
	ext := strings.ToLower(filepath.Ext(path))
	if !slices.Contains(art.AudioExts, ext) {
		return "", fmt.Errorf("not a sound file")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	mime := map[string]string{".wav": "audio/wav", ".ogg": "audio/ogg", ".mp3": "audio/mpeg"}[ext]
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b), nil
}

// ArtEnabled says whether the studio server can make art.
func (a *App) ArtEnabled() (bool, error) {
	c, err := a.artClient()
	if err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return c.Enabled(ctx)
}

var slugChars = regexp.MustCompile(`[^a-z0-9]+`)

// artSlug makes a name from a description: "A small knight!" -> small_knight.
func artSlug(s string) string {
	words := strings.Fields(slugChars.ReplaceAllString(strings.ToLower(s), " "))
	var kept []string
	for _, w := range words {
		if w == "a" || w == "an" || w == "the" {
			continue
		}
		kept = append(kept, w)
		if len(kept) == 4 {
			break
		}
	}
	n := strings.Join(kept, "_")
	if len(n) > 40 {
		n = strings.TrimRight(n[:40], "_")
	}
	if n == "" {
		n = "art"
	}
	return n
}

// artBody checks the form and turns it into the server's request.
func (a *App) artBody(ctx context.Context, c *art.Client, game string, r *ArtRequest) (map[string]any, map[string]any, error) {
	r.Kind = strings.TrimSpace(r.Kind)
	if art.Folder[r.Kind] == "" {
		return nil, nil, fmt.Errorf("pick what to make")
	}
	r.Description = strings.TrimSpace(r.Description)
	r.Lower, r.Upper = strings.TrimSpace(r.Lower), strings.TrimSpace(r.Upper)
	if r.Kind == "tileset" {
		if r.Lower == "" || r.Upper == "" {
			return nil, nil, fmt.Errorf("describe both terrains")
		}
		r.Description = r.Lower + " / " + r.Upper
	} else if r.Description == "" {
		if r.Kind == "voice" {
			return nil, nil, fmt.Errorf("write the line to say")
		}
		return nil, nil, fmt.Errorf("describe what to make")
	}
	r.Name = strings.TrimSpace(strings.ToLower(r.Name))
	if r.Name == "" {
		r.Name = artSlug(r.Description)
	}
	if err := art.CheckName(r.Name); err != nil {
		return nil, nil, err
	}

	body := map[string]any{"game": filepath.Base(game), "description": r.Description}
	settings := map[string]any{}
	if r.View != "" {
		body["view"] = art.View(r.View)
		settings["view"] = r.View
	}
	ref := func() ([]byte, error) {
		p := strings.TrimSpace(r.Reference)
		if !filepath.IsAbs(p) {
			p = filepath.Join(game, filepath.FromSlash(p))
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("could not read the starting picture: %v", err)
		}
		out, _, err := c.Reference(ctx, b, filepath.Base(game))
		if err != nil {
			return nil, fmt.Errorf("the starting picture: %w", err)
		}
		return out, nil
	}

	switch r.Kind {
	case "image":
		if r.Width == 0 {
			r.Width, r.Height = 32, 32
		}
		if r.Height == 0 {
			r.Height = r.Width
		}
		body["width"], body["height"], body["no_background"] = r.Width, r.Height, r.NoBackground
		if r.Best {
			body["quality"] = "best"
		}
		settings["size"] = fmt.Sprintf("%dx%d", r.Width, r.Height)
		settings["no_background"], settings["best"] = r.NoBackground, r.Best
	case "character":
		if r.Size == 0 {
			r.Size = 64
		}
		if r.Directions == 0 {
			r.Directions = 8
		}
		if r.Directions == 4 && r.Reference == "" {
			return nil, nil, fmt.Errorf("4 directions needs a starting picture; from a description Pixel Lab draws 8")
		}
		body["name"], body["size"], body["directions"] = r.Name, r.Size, r.Directions
		settings["size"], settings["directions"] = r.Size, r.Directions
		if r.Reference != "" {
			b, err := ref()
			if err != nil {
				return nil, nil, err
			}
			body["reference"] = b
			settings["ref"] = r.Reference
		}
	case "animate":
		if r.Reference == "" {
			return nil, nil, fmt.Errorf("pick the first frame to animate from")
		}
		if r.Frames == 0 {
			r.Frames = 8
		}
		b, err := ref()
		if err != nil {
			return nil, nil, err
		}
		body["first_frame"], body["frames"] = b, r.Frames
		settings["from"], settings["frames"] = r.Reference, r.Frames
	case "sound":
		if r.Seconds == 0 {
			r.Seconds = 2
		}
		body["seconds"] = r.Seconds
		settings["seconds"] = r.Seconds
	case "music":
		if r.Seconds == 0 {
			r.Seconds = 60
		}
		body["seconds"], body["vocals"] = r.Seconds, r.Vocals
		settings["seconds"], settings["vocals"] = r.Seconds, r.Vocals
	case "voice":
		if r.Voice == "" {
			r.Voice = fal.Voices[0]
		}
		if r.Speed == 0 {
			r.Speed = 1
		}
		body["voice"], body["speed"] = r.Voice, r.Speed
		settings["voice"], settings["speed"] = r.Voice, r.Speed
	case "tileset":
		if r.Tile == 0 {
			r.Tile = 16
		}
		body["lower"], body["upper"], body["transition"], body["tile"] = r.Lower, r.Upper, strings.TrimSpace(r.Transition), r.Tile
		settings["lower"], settings["upper"], settings["tile"] = r.Lower, r.Upper, r.Tile
		if t := strings.TrimSpace(r.Transition); t != "" {
			settings["transition"] = t
		}
	}
	for k, v := range settings {
		if v == "" || v == false {
			delete(settings, k)
		}
	}
	return body, settings, nil
}

func newArtID() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return time.Now().Format("20060102-150405") + "-" + hex.EncodeToString(b)
}

// ArtGenerate starts making art and returns at once; the tab hears
// art:changed when it is done.
func (a *App) ArtGenerate(r ArtRequest) (ArtItem, error) {
	game, err := a.artGame()
	if err != nil {
		return ArtItem{}, err
	}
	c, err := a.artClient()
	if err != nil {
		return ArtItem{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	body, settings, err := a.artBody(ctx, c, game, &r)
	cancel()
	if err != nil {
		return ArtItem{}, err
	}
	item := ArtItem{
		ID: newArtID(), Kind: r.Kind, Name: r.Name, Description: r.Description,
		Settings: settings, Status: "drawing", Started: time.Now().UTC().Truncate(time.Second),
		By: personName(a.snapshot()),
	}
	if err := writeArtItem(game, item); err != nil {
		return ArtItem{}, err
	}
	a.artRun(game, c, item, body)
	return item, nil
}

// artRun asks for the art, or picks up a job already asked for when body
// is nil, and saves the result in the background.
func (a *App) artRun(game string, c *art.Client, item ArtItem, body map[string]any) {
	artJobs.mu.Lock()
	if _, busy := artJobs.running[item.ID]; busy {
		artJobs.mu.Unlock()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	artJobs.running[item.ID] = cancel
	artJobs.mu.Unlock()

	go func() {
		defer func() {
			artJobs.mu.Lock()
			delete(artJobs.running, item.ID)
			artJobs.mu.Unlock()
			cancel()
			a.artNotify()
		}()
		// save writes item.json unless the generation was discarded
		// meanwhile, so a late write can't bring its folder back
		save := func() {
			if _, err := os.Stat(filepath.Join(artStaging(game), item.ID, "item.json")); err == nil {
				_ = writeArtItem(game, item)
			}
		}
		fail := func(err error) {
			item.Status = "failed"
			item.Error = err.Error()
			if errors.Is(ctx.Err(), context.Canceled) {
				item.Error = "Stopped."
			}
			save()
		}

		res := &art.Result{Job: item.Job, Status: "processing"}
		if body != nil {
			endpoint := item.Kind
			if item.EditOf != "" {
				endpoint = "edit"
			}
			var err error
			if res, err = c.Start(ctx, endpoint, body); err != nil {
				fail(err)
				return
			}
			if res.Job != "" {
				item.Job = res.Job
				save() // so a restart can pick it up
				a.artNotify()
			}
		}
		res, err := c.Wait(ctx, res, assetPoll, nil)
		if err != nil {
			fail(err)
			return
		}
		if item.EditOf != "" {
			art.NameEdited(res, item.Names)
		}
		if art.Audio(item.Kind) && len(res.Images) == 1 {
			res.Images[0].Name = item.Name // jump.wav, not sound.wav
		}
		rec := art.Record{
			Kind: item.Kind, Name: item.Name, Description: item.Description, Settings: item.Settings,
			Command: []string{"collab Art tab"}, By: item.By, Created: time.Now().UTC().Truncate(time.Second), Job: res.Job,
		}
		if _, err := os.Stat(filepath.Join(artStaging(game), item.ID)); err != nil {
			return // discarded while drawing
		}
		if err := art.SaveTo(filepath.Join(artStaging(game), item.ID, "files"), rec, res); err != nil {
			fail(err)
			return
		}
		item.Status, item.Error = "ready", ""
		save()
	}()
}

// ArtEdit changes a piece of art from a sentence ("make the cape blue")
// and returns the new generation, which is drawn in the background like
// any other. The original stays as it was. id is a generation or a piece
// already in the game; name is the result's, or empty for "<name>-edit".
func (a *App) ArtEdit(id, change, name string) (ArtItem, error) {
	game, err := a.artGame()
	if err != nil {
		return ArtItem{}, err
	}
	change = strings.TrimSpace(change)
	if change == "" {
		return ArtItem{}, fmt.Errorf("say what to change")
	}
	items, err := a.ArtList()
	if err != nil {
		return ArtItem{}, err
	}
	var src *ArtItem
	for i := range items {
		if items[i].ID == id {
			src = &items[i]
		}
	}
	if src == nil || len(src.Pics) == 0 {
		return ArtItem{}, fmt.Errorf("that art is gone, or has no pictures yet")
	}
	if art.Audio(src.Kind) {
		return ArtItem{}, fmt.Errorf("sound can't be edited; make it again with a changed description")
	}
	var pics []art.Picture
	for _, p := range src.Pics {
		path := p.Path
		if !filepath.IsAbs(path) {
			path = filepath.Join(game, filepath.FromSlash(path))
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return ArtItem{}, err
		}
		pics = append(pics, art.Picture{Name: strings.TrimSuffix(p.Name, filepath.Ext(p.Name)), PNG: b})
	}

	name = strings.TrimSpace(strings.ToLower(name))
	if name == "" {
		base := src.Name
		if len(base) > 55 {
			base = strings.TrimRight(base[:55], "-_")
		}
		name = base + "-edit"
	}
	if err := art.CheckName(name); err != nil {
		return ArtItem{}, err
	}
	c, err := a.artClient()
	if err != nil {
		return ArtItem{}, err
	}
	settings := map[string]any{"edit_of": src.Name}
	for k, v := range src.Settings {
		if k != "edit_of" {
			settings[k] = v
		}
	}
	item := ArtItem{
		ID: newArtID(), Kind: src.Kind, Name: name, Description: change, Settings: settings,
		Status: "drawing", Started: time.Now().UTC().Truncate(time.Second),
		By: personName(a.snapshot()), EditOf: src.Name,
	}
	for _, p := range pics {
		item.Names = append(item.Names, p.Name)
	}
	if err := writeArtItem(game, item); err != nil {
		return ArtItem{}, err
	}
	a.artRun(game, c, item, art.EditBody(filepath.Base(game), change, pics))
	return item, nil
}

func writeArtItem(game string, item ArtItem) error {
	dir := filepath.Join(artStaging(game), item.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	item.Pics = nil
	b, err := json.MarshalIndent(item, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "item.json.tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	// On Windows the swap fails while the tab happens to be reading the
	// old file, so give it a moment rather than lose the update.
	for i := 0; ; i++ {
		err = os.Rename(tmp, filepath.Join(dir, "item.json"))
		if err == nil || i == 40 {
			return err
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func readArtItem(game, id string) (ArtItem, error) {
	var item ArtItem
	if !validArtID(id) {
		return item, fmt.Errorf("no such art")
	}
	b, err := os.ReadFile(filepath.Join(artStaging(game), id, "item.json"))
	if err != nil {
		return item, fmt.Errorf("no such art")
	}
	err = json.Unmarshal(b, &item)
	item.ID = id
	return item, err
}

var artIDPattern = regexp.MustCompile(`^\d{8}-\d{6}-[0-9a-f]{6}$`)

func validArtID(id string) bool { return artIDPattern.MatchString(id) }

// ArtList is everything for the tab: this game's generations, newest
// first, then generated art already in the game that didn't come from
// this tab (the assistant's).
func (a *App) ArtList() ([]ArtItem, error) {
	game, err := a.artGame()
	if err != nil {
		return nil, err
	}
	items := []ArtItem{} // [] not null for the window, even when empty
	added := map[string]bool{}
	entries, _ := os.ReadDir(artStaging(game))
	var client *art.Client
	for _, e := range entries {
		if !e.IsDir() || !validArtID(e.Name()) {
			continue
		}
		item, err := readArtItem(game, e.Name())
		if err != nil {
			continue
		}
		if item.Status == "drawing" {
			artJobs.mu.Lock()
			_, running := artJobs.running[item.ID]
			artJobs.mu.Unlock()
			switch {
			case running:
			case item.Job != "":
				// started before collab last closed: wait for it again
				if client == nil {
					client, _ = a.artClient()
				}
				if client != nil {
					a.artRun(game, client, item, nil)
				}
			case time.Since(item.Started) > 10*time.Minute:
				item.Status, item.Error = "failed", "Interrupted before Pixel Lab started it."
				_ = writeArtItem(game, item)
			}
		}
		item.Pics = artPics(filepath.Join(artStaging(game), item.ID, "files"), "")
		for _, p := range item.AddedTo {
			added[p] = true
		}
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID > items[j].ID })

	// generated art in the game: assets/generated/<kind>/<name>/asset.json
	root := filepath.Join(game, filepath.FromSlash(art.Root))
	var inGame []ArtItem
	for kind, folder := range art.Folder {
		names, _ := os.ReadDir(filepath.Join(root, folder))
		for _, n := range names {
			dir := filepath.Join(root, folder, n.Name())
			rel := filepath.ToSlash(relTo(game, dir))
			if !n.IsDir() || added[rel] {
				continue
			}
			item := ArtItem{ID: "game:" + rel, Kind: kind, Name: n.Name(), Status: "ingame", Where: rel}
			if b, err := os.ReadFile(filepath.Join(dir, "asset.json")); err == nil {
				var rec art.Record
				if json.Unmarshal(b, &rec) == nil {
					item.Description, item.Settings, item.By, item.Started = rec.Description, rec.Settings, rec.By, rec.Created
				}
			}
			item.Pics = artPics(dir, rel)
			inGame = append(inGame, item)
		}
	}
	sort.Slice(inGame, func(i, j int) bool { return inGame[i].Started.After(inGame[j].Started) })
	return append(items, inGame...), nil
}

// artPics loads a folder's PNGs for the window. rel, when set, is the
// folder inside the game, for pics' paths.
func artPics(dir, rel string) []ArtPic {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var pics []ArtPic
	for _, e := range entries {
		ext := strings.ToLower(filepath.Ext(e.Name()))
		audio := slices.Contains(art.AudioExts, ext)
		if e.IsDir() || ext != ".png" && !audio {
			continue
		}
		p := ArtPic{Name: e.Name(), Audio: audio}
		if !audio {
			// sound is fetched when played (ArtSound): music is megabytes
			b, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil || len(b) > 4<<20 {
				continue
			}
			p.URL = "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)
		}
		if rel != "" {
			p.Path = rel + "/" + e.Name()
		} else {
			p.Path = filepath.Join(dir, e.Name())
		}
		pics = append(pics, p)
	}
	sort.Slice(pics, func(i, j int) bool { return artPicOrder(pics[i].Name) < artPicOrder(pics[j].Name) })
	return pics
}

// artPicOrder puts a character's views in compass order and everything
// else by name.
func artPicOrder(name string) string {
	dirs := []string{"south", "south-east", "east", "north-east", "north", "north-west", "west", "south-west"}
	base := strings.TrimSuffix(name, ".png")
	for i, d := range dirs {
		if base == d {
			return fmt.Sprintf("0%d", i)
		}
	}
	return "1" + name
}

// ArtChooseFolder opens the folder picker in the game and returns the
// folder chosen, relative to the game.
func (a *App) ArtChooseFolder(start string) (string, error) {
	game, err := a.artGame()
	if err != nil {
		return "", err
	}
	if a.ctx == nil {
		return "", fmt.Errorf("no window")
	}
	def := filepath.Join(game, filepath.FromSlash(start))
	dir, err := wruntime.OpenDirectoryDialog(a.ctx, wruntime.OpenDialogOptions{
		Title:            "Where in the game should it go?",
		DefaultDirectory: existingDir(def),
	})
	if err != nil || dir == "" {
		return "", err
	}
	rel, err := artInGame(game, dir)
	if err != nil {
		return "", err
	}
	return rel, nil
}

// ArtChooseImage opens the file picker for a starting picture.
func (a *App) ArtChooseImage() (string, error) {
	game, err := a.artGame()
	if err != nil {
		return "", err
	}
	if a.ctx == nil {
		return "", fmt.Errorf("no window")
	}
	return wruntime.OpenFileDialog(a.ctx, wruntime.OpenDialogOptions{
		Title:            "Pick a starting picture",
		DefaultDirectory: existingDir(filepath.Join(game, "assets")),
		Filters:          []wruntime.FileFilter{{DisplayName: "Pictures (*.png, *.jpg)", Pattern: "*.png;*.jpg;*.jpeg"}},
	})
}

// artInGame checks dir is a folder of the game you may put art in, and
// returns it relative to the game.
func artInGame(game, dir string) (string, error) {
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(game, filepath.FromSlash(dir))
	}
	dir = filepath.Clean(dir)
	if dir != game && !art.Inside(game, dir) {
		return "", fmt.Errorf("pick a folder inside the game")
	}
	rel := filepath.ToSlash(relTo(game, dir))
	if rel == "." {
		rel = ""
	}
	first := strings.SplitN(rel, "/", 2)[0]
	if strings.HasPrefix(first, ".") {
		return "", fmt.Errorf("%s is the game's own housekeeping; pick another folder", first)
	}
	return rel, nil
}

// ArtAdd copies a generation into the game: a single picture as
// <folder>/<name>.png, anything with several files as <folder>/<name>/
// with its asset.json. It returns where it went.
func (a *App) ArtAdd(id, folder, name string, overwrite bool) (string, error) {
	game, err := a.artGame()
	if err != nil {
		return "", err
	}
	item, err := readArtItem(game, id)
	if err != nil {
		return "", err
	}
	if item.Status != "ready" {
		return "", fmt.Errorf("it isn't ready yet")
	}
	name = strings.TrimSpace(strings.ToLower(name))
	if err := art.CheckName(name); err != nil {
		return "", err
	}
	rel, err := artInGame(game, folder)
	if err != nil {
		return "", err
	}
	src := filepath.Join(artStaging(game), id, "files")
	pngs := artPics(src, "")
	if len(pngs) == 0 {
		return "", fmt.Errorf("it has nothing to add")
	}
	dest := filepath.Join(game, filepath.FromSlash(rel))

	var where string
	if len(pngs) == 1 {
		target := filepath.Join(dest, name+strings.ToLower(filepath.Ext(pngs[0].Name)))
		if _, err := os.Stat(target); err == nil && !overwrite {
			return "", fmt.Errorf("%s already exists", filepath.ToSlash(relTo(game, target)))
		}
		if err := os.MkdirAll(dest, 0o755); err != nil {
			return "", err
		}
		if err := copyFile(pngs[0].Path, target); err != nil {
			return "", err
		}
		where = filepath.ToSlash(relTo(game, target))
	} else {
		target := filepath.Join(dest, name)
		if _, err := os.Stat(target); err == nil && !overwrite {
			return "", fmt.Errorf("%s already exists", filepath.ToSlash(relTo(game, target)))
		}
		files, err := os.ReadDir(src)
		if err != nil {
			return "", err
		}
		if err := os.MkdirAll(target, 0o755); err != nil {
			return "", err
		}
		for _, f := range files {
			if f.IsDir() {
				continue
			}
			if err := copyFile(filepath.Join(src, f.Name()), filepath.Join(target, f.Name())); err != nil {
				return "", err
			}
		}
		where = filepath.ToSlash(relTo(game, target))
	}

	item.AddedTo = append(item.AddedTo, where)
	if err := writeArtItem(game, item); err != nil {
		return "", err
	}
	a.artNotify()
	return where, nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := to + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, to)
}

// ArtStop stops a generation that is still drawing.
func (a *App) ArtStop(id string) error {
	artJobs.mu.Lock()
	stop := artJobs.running[id]
	artJobs.mu.Unlock()
	if stop == nil {
		return fmt.Errorf("it isn't drawing")
	}
	stop() // Wait cancels the job on Pixel Lab, then marks it stopped
	return nil
}

// ArtDiscard forgets a generation (stopping it first if it is drawing).
// Copies already added to the game stay.
func (a *App) ArtDiscard(id string) error {
	game, err := a.artGame()
	if err != nil {
		return err
	}
	if !validArtID(id) {
		return fmt.Errorf("no such art")
	}
	artJobs.mu.Lock()
	stop := artJobs.running[id]
	artJobs.mu.Unlock()
	if stop != nil {
		stop()
		// let the job's goroutine finish writing before the folder goes
		for i := 0; i < 30; i++ {
			artJobs.mu.Lock()
			_, still := artJobs.running[id]
			artJobs.mu.Unlock()
			if !still {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	if err := os.RemoveAll(filepath.Join(artStaging(game), id)); err != nil {
		return err
	}
	a.artNotify()
	return nil
}
