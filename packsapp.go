package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"collab/internal/art"
	"collab/internal/config"
	"collab/internal/packs"
)

// The studio's third-party asset catalog: free packs collab-server keeps,
// which members browse in the Assets tab (or with `collab asset packs ...`)
// and add to a game whole. This file is the window's side; the catalog
// client is internal/packs and the server is internal/server/packs.go.

// PackFile is one file of a pack, relative to the pack folder.
type PackFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// PackItem is one pack as the Assets tab sees it, with the folder it goes
// in by default.
type PackItem struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Kind        string     `json:"kind"`
	Author      string     `json:"author"`
	License     string     `json:"license"`
	Source      string     `json:"source"`
	Description string     `json:"description,omitempty"`
	Tags        []string   `json:"tags,omitempty"`
	Added       time.Time  `json:"added,omitempty"`
	Files       []PackFile `json:"files,omitempty"`
	FileCount   int        `json:"file_count,omitempty"`
	Bytes       int64      `json:"bytes,omitempty"`
	Thumb       []byte     `json:"thumb,omitempty"`
	Folder      string     `json:"folder"`
}

// PackCatalog is the pack list, plus whether it came from the cache because
// the server could not be reached.
type PackCatalog struct {
	Version string     `json:"version"`
	Packs   []PackItem `json:"packs"`
	Cached  bool       `json:"cached,omitempty"`
}

// packRecord is library.json, the record that travels with the files.
type packRecord struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Kind    string    `json:"kind"`
	Author  string    `json:"author,omitempty"`
	License string    `json:"license"`
	Source  string    `json:"source"`
	Files   []string  `json:"files"`
	Added   time.Time `json:"added"`
}

func fromPack(p packs.Pack) PackItem {
	it := PackItem{
		ID: p.ID, Name: p.Name, Kind: p.Kind, Author: p.Author, License: p.License,
		Source: p.Source, Description: p.Description, Tags: p.Tags, Added: p.Added,
		FileCount: p.FileCount, Bytes: p.Bytes, Thumb: p.Thumb, Folder: packs.Folder(p.Kind),
	}
	for _, f := range p.Files {
		it.Files = append(it.Files, PackFile{Path: f.Path, Size: f.Size})
	}
	return it
}

func packCatalog(items []packs.Pack, version string, cached bool) PackCatalog {
	out := PackCatalog{Version: version, Packs: []PackItem{}, Cached: cached}
	for _, p := range items {
		out.Packs = append(out.Packs, fromPack(p))
	}
	return out
}

func (a *App) packsClient() (*packs.Client, error) {
	server, token, _ := assetServer()
	return packs.NewClient(server, token)
}

// PacksList returns the third-party catalog. It asks the server first, with
// the version it already has so an unchanged catalog costs almost nothing;
// if the server is unreachable it falls back to the last copy on disk.
func (a *App) PacksList() (PackCatalog, error) {
	cache, cached := loadPackCache()
	since := ""
	if cached {
		since = cache.Version
	}

	var firstErr error
	c, err := a.packsClient()
	if err != nil {
		firstErr = err
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		idx, listErr := c.List(ctx, since)
		switch {
		case listErr == nil && idx.Unchanged && cached:
			return packCatalog(cache.Packs, cache.Version, false), nil
		case listErr == nil:
			if err := savePackCache(idx); err != nil {
				log.Printf("packs: keeping the catalog on disk: %v", err)
			}
			return packCatalog(idx.Packs, idx.Version, false), nil
		default:
			firstErr = listErr
		}
	}
	if cached {
		return packCatalog(cache.Packs, cache.Version, true), nil
	}
	return PackCatalog{}, firstErr
}

// PacksShow reads one pack with its files.
func (a *App) PacksShow(id string) (PackItem, error) {
	c, err := a.packsClient()
	if err != nil {
		return PackItem{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	p, err := c.Get(ctx, id)
	if err != nil {
		return PackItem{}, err
	}
	return fromPack(p), nil
}

// PacksAdd copies a whole pack into the game, writes library.json with its
// credit, and adds one line to CREDITS.md. It refuses an existing folder
// unless overwrite is set.
func (a *App) PacksAdd(id, folder, name string, overwrite bool) (string, error) {
	game, err := a.artGame()
	if err != nil {
		return "", err
	}
	c, err := a.packsClient()
	if err != nil {
		return "", err
	}
	where, err := addPackToGame(game, c, id, folder, name, overwrite)
	if err != nil {
		return "", err
	}
	a.artNotify()
	return where, nil
}

// addPackToGame is the work behind the window's PacksAdd and the
// assistant's `asset packs add`.
func addPackToGame(game string, c *packs.Client, id, folder, name string, overwrite bool) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	pack, err := c.Get(ctx, id)
	if err != nil {
		return "", err
	}
	if len(pack.Files) == 0 {
		return "", fmt.Errorf("the pack has no files")
	}

	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		name = pack.ID
	}
	if err := art.CheckName(name); err != nil {
		return "", err
	}
	if folder == "" {
		folder = packs.Folder(pack.Kind)
	}
	rel, err := packDestination(game, folder)
	if err != nil {
		return "", err
	}
	destRel := path.Join(rel, name)
	dest := filepath.FromSlash(destRel)
	root, err := os.OpenRoot(game)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if _, err := packDestination(game, destRel); err != nil {
		return "", err
	}
	if _, err := root.Lstat(dest); err == nil && !overwrite {
		return "", fmt.Errorf("%s already exists", destRel)
	}
	parent := filepath.Dir(dest)
	if err := root.MkdirAll(parent, 0755); err != nil {
		return "", err
	}
	tmp := filepath.Join(parent, ".pack-"+rand.Text())
	if err := root.Mkdir(tmp, 0755); err != nil {
		return "", err
	}
	defer root.RemoveAll(tmp)

	rec := packRecord{
		ID: pack.ID, Name: pack.Name, Kind: pack.Kind, Author: pack.Author,
		License: pack.License, Source: pack.Source,
		Added: time.Now().UTC().Truncate(time.Second),
	}
	for _, f := range pack.Files {
		relFile, err := packFilePath(f.Path)
		if err != nil {
			return "", err
		}
		if err := downloadPackFile(ctx, root, c, pack.ID, f.Path, filepath.Join(tmp, filepath.FromSlash(relFile))); err != nil {
			return "", fmt.Errorf("%s: %v", f.Path, err)
		}
		rec.Files = append(rec.Files, relFile)
	}
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return "", err
	}
	if err := root.WriteFile(filepath.Join(tmp, "library.json"), append(b, '\n'), 0o644); err != nil {
		return "", err
	}

	if err := swapPackDir(root, tmp, dest, overwrite, pack); err != nil {
		return "", err
	}
	return destRel, nil
}

func packDestination(game, folder string) (string, error) {
	folder = strings.ReplaceAll(folder, "\\", "/")
	if strings.TrimSpace(folder) == "" || strings.Contains(folder, ":") || !filepath.IsLocal(filepath.FromSlash(folder)) {
		return "", fmt.Errorf("choose a relative folder inside the game")
	}
	rel, err := artInGame(game, folder)
	if err != nil {
		return "", err
	}
	probe := game
	for _, part := range strings.Split(rel, "/") {
		switch strings.ToLower(part) {
		case ".git", ".godot", ".collab":
			return "", fmt.Errorf("reserved folder %q", part)
		}
		probe = filepath.Join(probe, part)
		info, err := os.Lstat(probe)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			return "", fmt.Errorf("%s must be a directory without links", probe)
		}
	}
	return rel, nil
}

// downloadPackFile streams one file of a pack to target.
func downloadPackFile(ctx context.Context, root *os.Root, c *packs.Client, id, name, target string) error {
	body, err := c.Download(ctx, id, name)
	if err != nil {
		return err
	}
	defer body.Close()
	if err := root.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	out, err := root.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, body)
	if err := out.Close(); copyErr == nil {
		copyErr = err
	}
	return copyErr
}

// packFilePath checks a pack file's relative path and returns it clean, so
// a broken server answer cannot write outside the pack folder.
func packFilePath(p string) (string, error) {
	if !fs.ValidPath(p) || p == "." || !filepath.IsLocal(filepath.FromSlash(p)) || strings.ContainsAny(p, ":\\") || strings.EqualFold(p, "library.json") {
		return "", fmt.Errorf("%q is not a plain file name", p)
	}
	return p, nil
}

// Serialize the directory swap and shared credits update across UI imports.
var packInstallMu sync.Mutex

func swapPackDir(root *os.Root, tmp, dest string, overwrite bool, pack packs.Pack) error {
	packInstallMu.Lock()
	defer packInstallMu.Unlock()
	backup := dest + ".old-" + rand.Text()
	info, err := root.Lstat(dest)
	hadOld := err == nil
	if hadOld {
		if !overwrite || !info.IsDir() {
			return fmt.Errorf("%s already exists", dest)
		}
		if err := root.Rename(dest, backup); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err = root.Rename(tmp, dest); err == nil {
		if err = addPackCredit(root, pack); err == nil {
			if hadOld {
				return root.RemoveAll(backup)
			}
			return nil
		}
		if undo := root.Rename(dest, tmp); undo != nil {
			return errors.Join(err, undo)
		}
	}
	if hadOld {
		return errors.Join(err, root.Rename(backup, dest))
	}
	return err
}

// addPackCredit puts the pack's credit in CREDITS.md, once per source.
func addPackCredit(root *os.Root, pack packs.Pack) error {
	const creditPath = "CREDITS.md"
	mode := fs.FileMode(0644)
	if info, err := root.Lstat(creditPath); err == nil {
		if !info.Mode().IsRegular() {
			return errors.New("CREDITS.md must be a regular file")
		}
		mode = info.Mode().Perm()
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	b, err := root.ReadFile(creditPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	text := string(b)
	if strings.Contains(text, " — "+pack.Source) {
		return nil
	}
	line := fmt.Sprintf("- %s — %s — %s — %s", pack.Name, pack.Author, pack.License, pack.Source)
	tmp := ".credits-" + rand.Text()
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	_, err = f.WriteString(addCreditLine(text, line))
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return root.Rename(tmp, creditPath)
}

// addCreditLine adds line under "## Free assets", creating the heading (and
// the file's title) when needed.
func addCreditLine(text, line string) string {
	const heading = "## Free assets"
	idx := strings.Index(text, heading)
	if idx < 0 {
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		if text != "" {
			text += "\n"
		}
		if !strings.HasPrefix(text, "#") {
			text = "# Credits\n\n" + text
		}
		return text + heading + "\n\n" + line + "\n"
	}
	after := idx + len(heading)
	// move to the end of the heading's line
	for after < len(text) && text[after] != '\n' && text[after] != '\r' {
		after++
	}
	if after == len(text) {
		return text + "\n\n" + line + "\n"
	}
	if text[after] == '\r' {
		after++
	}
	if after < len(text) && text[after] == '\n' {
		after++
	}
	if after >= len(text) {
		return text + "\n" + line + "\n"
	}
	// keep one blank line after the heading
	if strings.HasPrefix(text[after:], "\r\n") {
		after += 2
	} else if strings.HasPrefix(text[after:], "\n") {
		after++
	}
	return text[:after] + line + "\n" + text[after:]
}

// cache

type cachedPacks struct {
	Version string       `json:"version"`
	Packs   []packs.Pack `json:"packs"`
}

func loadPackCache() (cachedPacks, bool) {
	p, err := config.Sub("packs.json")
	if err != nil {
		return cachedPacks{}, false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return cachedPacks{}, false
	}
	var c cachedPacks
	if err := json.Unmarshal(b, &c); err != nil || c.Version == "" || c.Packs == nil {
		return cachedPacks{}, false
	}
	return c, true
}

func savePackCache(idx packs.Index) error {
	p, err := config.Sub("packs.json")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(cachedPacks{Version: idx.Version, Packs: idx.Packs})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".packs-*.json")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, p)
}
