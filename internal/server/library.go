package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Library is the studio's catalog of free asset packs: sprites, tiles,
// sounds, fonts and so on, kept on the server so members can pull them
// into a game without hunting for them or signing up anywhere. Packs are
// added and removed by whoever runs the server (collab-server library);
// members can only read.
//
// A pack is a folder under the library root with a pack.json describing
// where it came from and its license, plus the files themselves.
type Library struct {
	Auth MemberAuth
	dir  string

	mu      sync.Mutex
	packs   map[string]*Pack
	scanned time.Time

	authMu sync.Mutex
	seen   map[string]authHit
	clock  func() time.Time
}

// Pack is one free asset pack. Files is filled in when a single pack is
// read; the index leaves it out and reports FileCount and Bytes instead.
type Pack struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Author      string     `json:"author,omitempty"`
	License     string     `json:"license,omitempty"`
	Source      string     `json:"source,omitempty"`
	Description string     `json:"description,omitempty"`
	Tags        []string   `json:"tags,omitempty"`
	Added       time.Time  `json:"added,omitempty"`
	Files       []PackFile `json:"files,omitempty"`

	FileCount int   `json:"file_count,omitempty"`
	Bytes     int64 `json:"bytes,omitempty"`
}

// PackFile is one file of a pack, named relative to the pack folder with
// forward slashes.
type PackFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

var packID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// CheckPackID accepts lowercase ids like "kenney-platformer".
func CheckPackID(id string) error {
	if !packID.MatchString(id) {
		return fmt.Errorf("the pack id %q should be lowercase letters, digits, - or _ (like kenney-platformer), at most 64", id)
	}
	return nil
}

// OpenLibrary indexes the packs under dir, which may not exist yet.
func OpenLibrary(dir string, auth MemberAuth) (*Library, error) {
	l := &Library{Auth: auth, dir: dir, packs: map[string]*Pack{}, seen: map[string]authHit{}, clock: time.Now}
	if err := l.scan(); err != nil {
		return nil, err
	}
	return l, nil
}

// Dir is where the packs live.
func (l *Library) Dir() string { return l.dir }

// scan re-reads the pack folders, but only when the root has changed
// since the last look, so a running server sees packs added by the
// collab-server command without watching files.
func (l *Library) scan() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	st, err := os.Stat(l.dir)
	if errors.Is(err, os.ErrNotExist) {
		l.packs, l.scanned = map[string]*Pack{}, time.Now()
		return nil
	}
	if err != nil {
		return err
	}
	if !l.scanned.IsZero() && st.ModTime().Equal(l.scanned) {
		return nil
	}
	return l.scanLocked()
}

// rescan re-reads the packs now, for changes this process made itself:
// the root's modification time may be too coarse to notice them.
func (l *Library) rescan() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.scanLocked()
}

func (l *Library) scanLocked() error {
	entries, err := os.ReadDir(l.dir)
	if err != nil {
		return err
	}
	packs := map[string]*Pack{}
	for _, e := range entries {
		if !e.IsDir() || !packID.MatchString(e.Name()) {
			continue
		}
		p, err := readPack(filepath.Join(l.dir, e.Name()))
		if err != nil {
			// a half-copied or hand-broken pack must not take the
			// whole library down
			log.Printf("library: skipping %s: %v", e.Name(), err)
			continue
		}
		p.ID = e.Name()
		packs[p.ID] = p
	}
	l.packs = packs
	st, err := os.Stat(l.dir)
	if err == nil {
		l.scanned = st.ModTime()
	}
	return nil
}

func readPack(dir string) (*Pack, error) {
	b, err := os.ReadFile(filepath.Join(dir, "pack.json"))
	if err != nil {
		return nil, err
	}
	var p Pack
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("pack.json: %v", err)
	}
	p.Files = nil
	err = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			return nil
		}
		if rel == "pack.json" || !d.Type().IsRegular() {
			return nil // metadata, or a link we won't follow
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		p.Files = append(p.Files, PackFile{Path: rel, Size: info.Size()})
		p.Bytes += info.Size()
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(p.Files, func(i, j int) bool { return p.Files[i].Path < p.Files[j].Path })
	p.FileCount = len(p.Files)
	return &p, nil
}

// List returns every pack, newest name order, optionally narrowed by q
// (matches the name, id, description, author or tags) and tag.
func (l *Library) List(q, tag string) []Pack {
	_ = l.scan()
	q, tag = strings.ToLower(strings.TrimSpace(q)), strings.ToLower(strings.TrimSpace(tag))

	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]Pack, 0, len(l.packs))
	for _, p := range l.packs {
		hasTag := tag == ""
		for _, t := range p.Tags {
			if strings.ToLower(t) == tag {
				hasTag = true
			}
		}
		if !hasTag {
			continue
		}
		if q != "" {
			hay := strings.ToLower(strings.Join([]string{p.ID, p.Name, p.Author, p.Description, strings.Join(p.Tags, " ")}, " "))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		s := *p
		s.Files = nil
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Get returns one pack with its file list.
func (l *Library) Get(id string) (Pack, bool) {
	_ = l.scan()
	l.mu.Lock()
	defer l.mu.Unlock()
	p, ok := l.packs[id]
	if !ok {
		return Pack{}, false
	}
	return *p, true
}

// OpenFile opens one file of a pack, refusing anything outside it.
func (l *Library) OpenFile(id, name string) (*os.File, os.FileInfo, error) {
	if err := CheckPackID(id); err != nil {
		return nil, nil, os.ErrNotExist
	}
	clean := path.Clean("/" + strings.ReplaceAll(name, `\`, "/"))
	clean = strings.TrimPrefix(clean, "/")
	if clean == "" || clean == "." || clean == "pack.json" || strings.HasPrefix(clean, "../") {
		return nil, nil, os.ErrNotExist
	}
	root := filepath.Join(l.dir, id)
	abs := filepath.Join(root, filepath.FromSlash(clean))
	if rel, err := filepath.Rel(root, abs); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, nil, os.ErrNotExist
	}
	f, err := os.Open(abs)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		return nil, nil, os.ErrNotExist
	}
	return f, info, nil
}

// AddPack copies the folder src into the library as pack, replacing an
// existing pack of that id only when replace is set. It copies to a
// temporary folder first, so a half-copied pack is never visible.
func (l *Library) AddPack(src string, pack Pack, replace bool) error {
	if err := CheckPackID(pack.ID); err != nil {
		return err
	}
	if strings.TrimSpace(pack.Name) == "" {
		return fmt.Errorf("the pack needs a name")
	}
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a folder", src)
	}
	if err := os.MkdirAll(l.dir, 0o755); err != nil {
		return err
	}
	dest := filepath.Join(l.dir, pack.ID)
	if _, err := os.Stat(dest); err == nil && !replace {
		return fmt.Errorf("pack %q already exists: pass --replace to update it", pack.ID)
	}

	tmp, err := os.MkdirTemp(l.dir, ".tmp-"+pack.ID+"-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp) // gone after the rename; cleans up on failure

	if err := copyTree(src, tmp); err != nil {
		return err
	}
	pack.Files, pack.FileCount, pack.Bytes = nil, 0, 0
	if pack.Added.IsZero() {
		pack.Added = time.Now().UTC().Truncate(time.Second)
	}
	b, err := json.MarshalIndent(pack, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tmp, "pack.json"), append(b, '\n'), 0o644); err != nil {
		return err
	}

	old := tmp + ".old"
	if err := os.Rename(dest, old); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Rename(old, dest)
		return err
	}
	_ = os.RemoveAll(old)
	return l.rescan()
}

// RemovePack deletes a pack.
func (l *Library) RemovePack(id string) error {
	if err := CheckPackID(id); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(l.dir, id)); err != nil {
		return fmt.Errorf("no pack %q", id)
	}
	if err := os.RemoveAll(filepath.Join(l.dir, id)); err != nil {
		return err
	}
	return l.rescan()
}

// copyTree copies the regular files and folders of src into dst,
// refusing links so a pack can't pull in something outside itself.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		target := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(target, 0o755)
		case d.Type().IsRegular():
			in, err := os.Open(p)
			if err != nil {
				return err
			}
			defer in.Close()
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			out, err := os.Create(target)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, in); err != nil {
				out.Close()
				return err
			}
			return out.Close()
		default:
			return fmt.Errorf("%s: only regular files and folders go in a pack", rel)
		}
	})
}

func (l *Library) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/library", l.member(l.handleList))
	mux.HandleFunc("GET /api/library/{id}", l.member(l.handlePack))
	mux.HandleFunc("GET /api/library/{id}/files/{path...}", l.member(l.handleFile))
}

// member checks the forge token in "Authorization: token <t>", the same
// way art generation does.
func (l *Library) member(h memberHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "token ")
		token = strings.TrimSpace(token)
		if !ok || token == "" {
			writeError(w, http.StatusUnauthorized, "sign in first")
			return
		}
		sum := sha256.Sum256([]byte(token))
		key := hex.EncodeToString(sum[:])

		l.authMu.Lock()
		hit, cached := l.seen[key]
		l.authMu.Unlock()
		if !cached || l.clock().After(hit.expires) {
			m, err := l.Auth.Member(r.Context(), token)
			if err != nil {
				if errors.Is(err, ErrBadToken) {
					writeError(w, http.StatusUnauthorized, "token not recognized")
					return
				}
				log.Printf("library: checking a token: %v", err)
				writeError(w, http.StatusBadGateway, "could not reach the forge")
				return
			}
			hit = authHit{member: m, expires: l.clock().Add(authCacheFor)}
			l.authMu.Lock()
			for k, v := range l.seen {
				if l.clock().After(v.expires) {
					delete(l.seen, k)
				}
			}
			l.seen[key] = hit
			l.authMu.Unlock()
		}
		h(w, r, hit.member)
	}
}

func (l *Library) handleList(w http.ResponseWriter, r *http.Request, member string) {
	packs := l.List(r.URL.Query().Get("q"), r.URL.Query().Get("tag"))
	writeJSON(w, http.StatusOK, map[string]any{"packs": packs})
}

func (l *Library) handlePack(w http.ResponseWriter, r *http.Request, member string) {
	p, ok := l.Get(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "no such asset pack")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (l *Library) handleFile(w http.ResponseWriter, r *http.Request, member string) {
	f, info, err := l.OpenFile(r.PathValue("id"), r.PathValue("path"))
	if errors.Is(err, os.ErrNotExist) {
		writeError(w, http.StatusNotFound, "no such file")
		return
	}
	if err != nil {
		log.Printf("library: reading %s/%s: %v", r.PathValue("id"), r.PathValue("path"), err)
		writeError(w, http.StatusInternalServerError, "could not read the file")
		return
	}
	defer f.Close()
	w.Header().Set("Content-Length", fmt.Sprint(info.Size()))
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}
