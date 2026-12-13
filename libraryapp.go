package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"collab/internal/art"
)

// The studio's shared asset library: art and sound a member shared, which
// anyone can browse in the Assets tab or with
// `collab asset library ...` (librarycmd.go) and put in a game.
//
// The server keeps the files (internal/server/library.go); the app only
// reads and writes them. Both the window and the assistant go through the
// helpers here, so they do the same thing.

// LibraryFile is one file of a shared asset.
type LibraryFile struct {
	Name string `json:"name"`
	Ext  string `json:"ext,omitempty"`
	Data []byte `json:"data,omitempty"`
}

// LibraryItem is one asset of the shared library.
type LibraryItem struct {
	ID          string         `json:"id"`
	Kind        string         `json:"kind"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Settings    map[string]any `json:"settings,omitempty"`
	By          string         `json:"by,omitempty"`
	Member      string         `json:"member,omitempty"`
	Game        string         `json:"game,omitempty"`
	Created     time.Time      `json:"created"`
	Files       []LibraryFile  `json:"files"`
	Thumb       []byte         `json:"thumb,omitempty"`
}

func fromLibrary(it art.LibraryItem) LibraryItem {
	out := LibraryItem{
		ID: it.ID, Kind: it.Kind, Name: it.Name, Description: it.Description, Settings: it.Settings,
		By: it.By, Member: it.Member, Game: it.Game, Created: it.Created, Thumb: it.Thumb,
	}
	for _, f := range it.Files {
		out.Files = append(out.Files, LibraryFile{Name: f.Name, Ext: f.Ext, Data: f.Data})
	}
	return out
}

func fromLibraryList(items []art.LibraryItem) []LibraryItem {
	out := []LibraryItem{}
	for _, it := range items {
		out = append(out, fromLibrary(it))
	}
	return out
}

// LibraryList searches the shared library for the Assets tab: q matches
// words across name, kind, description, author, game and settings, and kind
// narrows to one asset kind. Both may be empty for everything, newest first.
func (a *App) LibraryList(q, kind string) ([]LibraryItem, error) {
	c, err := a.artClient()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	items, err := c.Library(ctx, strings.TrimSpace(q), strings.TrimSpace(kind))
	if err != nil {
		return nil, err
	}
	return fromLibraryList(items), nil
}

// LibraryShow reads one shared asset with its files.
func (a *App) LibraryShow(id string) (LibraryItem, error) {
	c, err := a.artClient()
	if err != nil {
		return LibraryItem{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	it, err := c.LibraryGet(ctx, id)
	if err != nil {
		return LibraryItem{}, err
	}
	return fromLibrary(it), nil
}

// LibraryAdd puts a shared asset in the game, like ArtAdd does with a draft.
func (a *App) LibraryAdd(id, folder, name string, overwrite bool) (string, error) {
	game, err := a.artGame()
	if err != nil {
		return "", err
	}
	c, err := a.artClient()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	item, err := c.LibraryGet(ctx, id)
	if err != nil {
		return "", err
	}
	where, err := addLibraryFiles(game, item, folder, name, overwrite)
	if err != nil {
		return "", err
	}
	a.artNotify()
	return where, nil
}

// LibraryPublish shares one of this game's drafts with the studio.
func (a *App) LibraryPublish(id string) (LibraryItem, error) {
	game, err := a.artGame()
	if err != nil {
		return LibraryItem{}, err
	}
	c, err := a.artClient()
	if err != nil {
		return LibraryItem{}, err
	}
	it, err := publishDraft(c, game, id, "")
	if err != nil {
		return LibraryItem{}, err
	}
	return fromLibrary(it), nil
}

// LibraryRemove takes a shared asset out of the library (the member who
// shared it only).
func (a *App) LibraryRemove(id string) error {
	c, err := a.artClient()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return c.LibraryRemove(ctx, id)
}

// publishDraft reads a ready draft and shares its files, under name when
// name is given.
func publishDraft(c *art.Client, game, id, name string) (art.LibraryItem, error) {
	item, err := readArtItem(game, id)
	if err != nil {
		return art.LibraryItem{}, err
	}
	if item.Status != "ready" {
		return art.LibraryItem{}, fmt.Errorf("it isn't ready yet")
	}
	if name = strings.TrimSpace(strings.ToLower(name)); name != "" {
		if err := art.CheckName(name); err != nil {
			return art.LibraryItem{}, err
		}
		item.Name = name
	}
	pics := artPics(filepath.Join(artStaging(game), id, "files"), "")
	if len(pics) == 0 {
		return art.LibraryItem{}, fmt.Errorf("it has nothing to share")
	}
	out := art.LibraryItem{
		Kind: item.Kind, Name: item.Name, Description: item.Description,
		Settings: item.Settings, Game: filepath.Base(game), By: item.By,
	}
	for _, p := range pics {
		b, err := os.ReadFile(p.Path)
		if err != nil {
			return art.LibraryItem{}, err
		}
		out.Files = append(out.Files, art.LibraryFile{
			Name: p.Name, Ext: strings.TrimPrefix(strings.ToLower(filepath.Ext(p.Name)), "."), Data: b,
		})
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return c.LibraryPublish(ctx, out)
}

// addLibraryFiles copies a shared asset into the game: one file as
// <folder>/<name>.<ext>, several as <folder>/<name>/ with an asset.json.
func addLibraryFiles(game string, item art.LibraryItem, folder, name string, overwrite bool) (string, error) {
	name = strings.TrimSpace(strings.ToLower(name))
	if name == "" {
		name = item.Name
	}
	if err := art.CheckName(name); err != nil {
		return "", err
	}
	rel, err := artInGame(game, folder)
	if err != nil {
		return "", err
	}
	if len(item.Files) == 0 {
		return "", fmt.Errorf("it has nothing to add")
	}
	dest := filepath.Join(game, filepath.FromSlash(rel))

	if len(item.Files) == 1 {
		f := item.Files[0]
		ext := strings.ToLower(filepath.Ext(f.Name))
		target := filepath.Join(dest, name+ext)
		if _, err := os.Stat(target); err == nil && !overwrite {
			return "", fmt.Errorf("%s already exists", filepath.ToSlash(relTo(game, target)))
		}
		if err := os.MkdirAll(dest, 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(target, f.Data, 0o644); err != nil {
			return "", err
		}
		return filepath.ToSlash(relTo(game, target)), nil
	}

	target := filepath.Join(dest, name)
	if _, err := os.Stat(target); err == nil && !overwrite {
		return "", fmt.Errorf("%s already exists", filepath.ToSlash(relTo(game, target)))
	}
	if err := os.MkdirAll(target, 0o755); err != nil {
		return "", err
	}
	rec := art.Record{
		Kind: item.Kind, Name: name, Description: item.Description, Settings: item.Settings,
		Command: []string{"asset library add " + item.ID}, By: item.By,
		Created: time.Now().UTC().Truncate(time.Second),
	}
	for _, f := range item.Files {
		n := filepath.Base(f.Name)
		if n != f.Name || strings.Contains(n, "..") || n == "asset.json" {
			return "", fmt.Errorf("%q is not a plain file name", f.Name)
		}
		if err := os.WriteFile(filepath.Join(target, n), f.Data, 0o644); err != nil {
			return "", err
		}
		rec.Files = append(rec.Files, n)
	}
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(target, "asset.json"), append(b, '\n'), 0o644); err != nil {
		return "", err
	}
	return filepath.ToSlash(relTo(game, target)), nil
}

// libraryClient is the client the library commands use.
func libraryClient() (*art.Client, error) {
	server, token, _ := assetServer()
	return art.NewClient(server, token)
}
