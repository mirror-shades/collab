package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"collab/internal/server"
)

// packsInspect turns a downloaded zip into a catalog entry: it hashes the
// archive, lists the files a pack may hold (after stripping the archive
// prefix), picks a preview, and prints the JSON `packs add` accepts. It does
// not keep the zip.

type inspectOptions struct {
	ID, Name, Kind, Author, License, Source, Archive, Prefix string
	Preview, PreviewEntry, Description, Tags                 string
}

func packsInspect(args []string) {
	fs := flag.NewFlagSet("packs inspect", flag.ExitOnError)
	id := fs.String("id", "", "pack id (default: from the zip name)")
	name := fs.String("name", "", "pack name (default: the id)")
	kind := fs.String("kind", "", "tiles, sprites, ui, sfx or music")
	author := fs.String("author", "", "who made it")
	license := fs.String("license", "", "CC0-1.0, CC-BY-3.0, CC-BY-4.0, OGA-BY-3.0 or MIT")
	source := fs.String("source", "", "the pack's page (an http(s) link)")
	archive := fs.String("archive", "", "the zip's own http(s) link")
	prefix := fs.String("prefix", "", "folder inside the zip to strip")
	preview := fs.String("preview", "", "a local PNG to use as the thumbnail")
	previewEntry := fs.String("preview-entry", "", "a PNG inside the zip to use as the thumbnail")
	description := fs.String("description", "", "what is in it")
	tags := fs.String("tags", "", "comma separated, like tiles,platformer")
	pos := parseFlags(fs, args)
	if len(pos) != 1 {
		log.Fatal("usage: collab-server packs inspect <pack.zip> --id ID --name NAME --kind KIND --author ... --license ... --source URL --archive URL")
	}
	pack, err := inspectPack(pos[0], inspectOptions{
		ID: *id, Name: *name, Kind: *kind, Author: *author, License: *license,
		Source: *source, Archive: *archive, Prefix: *prefix,
		Preview: *preview, PreviewEntry: *previewEntry,
		Description: *description, Tags: *tags,
	})
	if err != nil {
		log.Fatal(err)
	}
	b, err := json.MarshalIndent(pack, "", "  ")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(string(b))
}

func inspectPack(zipPath string, opt inspectOptions) (server.Pack, error) {
	f, err := os.Open(zipPath)
	if err != nil {
		return server.Pack{}, err
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		f.Close()
		return server.Pack{}, err
	}
	f.Close()
	sha := hex.EncodeToString(h.Sum(nil))

	prefix := strings.ReplaceAll(strings.TrimSpace(opt.Prefix), `\`, "/")
	prefix = strings.Trim(prefix, "/")
	if prefix != "" {
		prefix += "/"
	}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return server.Pack{}, fmt.Errorf("%s is not a zip file: %v", zipPath, err)
	}
	defer zr.Close()

	var files []server.PackFile
	var thumb []byte
	var firstPNG []byte
	var total int64
	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() {
			continue
		}
		name := strings.ReplaceAll(zf.Name, `\`, "/")
		name = strings.TrimPrefix(name, "./")
		rel := name
		if prefix != "" {
			if !strings.HasPrefix(name, prefix) {
				continue
			}
			rel = strings.TrimPrefix(name, prefix)
		}
		if rel == "" || rel == "preview.png" || rel == "pack.json" || rel == "library.json" {
			continue
		}
		if !server.PackFileAllowed(rel) {
			continue
		}
		files = append(files, server.PackFile{Path: rel, Size: int64(zf.UncompressedSize64)})
		total += int64(zf.UncompressedSize64)
		if firstPNG == nil && strings.EqualFold(path.Ext(rel), ".png") && zf.UncompressedSize64 <= 64<<10 {
			if b, err := readZipFile(zf, 64<<10); err == nil {
				firstPNG = b
			}
		}
	}
	if len(files) == 0 {
		if prefix != "" {
			return server.Pack{}, fmt.Errorf("the zip has no files under %q", prefix)
		}
		return server.Pack{}, fmt.Errorf("the zip has no .png, .wav, .ogg, .mp3, .txt or .md files")
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })

	thumb = firstPNG
	if opt.PreviewEntry != "" {
		want := strings.TrimPrefix(strings.ReplaceAll(opt.PreviewEntry, `\`, "/"), "./")
		found := false
		for _, zf := range zr.File {
			name := strings.TrimPrefix(strings.ReplaceAll(zf.Name, `\`, "/"), "./")
			if name != want && name != prefix+want {
				continue
			}
			b, err := readZipFile(zf, 64<<10)
			if err != nil {
				return server.Pack{}, err
			}
			thumb, found = b, true
			break
		}
		if !found {
			return server.Pack{}, fmt.Errorf("the zip has no %q", opt.PreviewEntry)
		}
	}
	if opt.Preview != "" {
		b, err := os.ReadFile(opt.Preview)
		if err != nil {
			return server.Pack{}, err
		}
		if len(b) > 64<<10 {
			return server.Pack{}, fmt.Errorf("%s is larger than 64 KB; resize it first", opt.Preview)
		}
		thumb = b
	}

	id := strings.TrimSpace(opt.ID)
	if id == "" {
		id = inspectSlug(filepath.Base(zipPath))
	}
	name := strings.TrimSpace(opt.Name)
	if name == "" {
		name = id
	}
	var tags []string
	for _, t := range strings.Split(opt.Tags, ",") {
		if t = strings.TrimSpace(t); t != "" {
			tags = append(tags, t)
		}
	}
	pack := server.Pack{
		ID: id, Name: name, Kind: opt.Kind, Author: opt.Author,
		License: opt.License, Source: opt.Source, Archive: opt.Archive,
		SHA256: sha, ArchivePrefix: prefix, Description: opt.Description,
		Tags: tags, Files: files, FileCount: len(files), Bytes: total, Thumb: thumb,
		Added: time.Now().UTC().Truncate(time.Second),
	}
	if len(files) > 200 || total > 64<<20 {
		fmt.Fprintf(os.Stderr, "warning: %d files, %s; a pack can hold 200 files and 64 MB. Trim `files` before `packs add`.\n",
			len(files), humanBytes(total))
	}
	return pack, nil
}

func readZipFile(zf *zip.File, limit int64) ([]byte, error) {
	rc, err := zf.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("%s is larger than %d KB", zf.Name, limit>>10)
	}
	return b, nil
}

// inspectSlug turns "Kenney Platformer.zip" into "kenney-platformer".
func inspectSlug(s string) string {
	s = strings.TrimSuffix(strings.TrimSuffix(s, ".zip"), ".ZIP")
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		default:
			if !dash {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	id := strings.Trim(b.String(), "-")
	if len(id) > 64 {
		id = strings.Trim(id[:64], "-")
	}
	return id
}
