package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Library is the studio's shared asset library: art and sound a member
// shared, which anyone in the studio can put in a game. Files live under
// Dir/<id>/, one folder per entry, next to an item.json.
//
// Generation is not needed to use it: it only stores and hands back files,
// so it runs even when Pixel Lab and fal.ai are off.
type Library struct {
	Auth MemberAuth
	Dir  string

	mu    sync.Mutex // publishing and removing, one at a time
	gate  *memberGate
	clock func() time.Time
}

// LibraryFile is one file of a library entry; Data is base64 in JSON and
// left out of list answers.
type LibraryFile struct {
	Name string `json:"name"`
	Ext  string `json:"ext,omitempty"`
	Data []byte `json:"data,omitempty"`
}

// LibraryItem is one shared asset.
type LibraryItem struct {
	ID          string         `json:"id"`
	Kind        string         `json:"kind"` // image, character, animate, tileset, sound, music, voice
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Settings    map[string]any `json:"settings,omitempty"`
	By          string         `json:"by,omitempty"`     // display name, for the picker
	Member      string         `json:"member,omitempty"` // forge login: who may remove it
	Game        string         `json:"game,omitempty"`   // where it was made
	Created     time.Time      `json:"created"`
	Files       []LibraryFile  `json:"files"`
	// Thumb is the first picture, for the picker's grid; only in lists.
	Thumb []byte `json:"thumb,omitempty"`
}

// libraryKinds are the kinds a game can carry (see art.Folder).
var libraryKinds = map[string]bool{
	"image": true, "character": true, "animate": true,
	"tileset": true, "sound": true, "music": true, "voice": true,
}

// libraryExts are the file types the app can add to a game.
var libraryExts = map[string]bool{".png": true, ".wav": true, ".ogg": true, ".mp3": true}

const (
	maxLibraryFiles = 32
	maxLibraryQuery = 200
	maxThumb        = 256 << 10
)

var libraryIDPattern = regexp.MustCompile(`^\d{8}-\d{6}-[0-9a-f]{6}$`)
var libraryFileName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,100}$`)
var libraryNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,59}$`)

// OpenLibrary prepares the shared library under dir.
func OpenLibrary(auth MemberAuth, dir string) (*Library, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	l := &Library{Auth: auth, Dir: dir, clock: time.Now}
	l.gate = newMemberGate(auth)
	l.gate.clock = func() time.Time { return l.clock() }
	return l, nil
}

func (l *Library) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/library", l.member(l.handleList))
	mux.HandleFunc("GET /api/library/{id}", l.member(l.handleGet))
	mux.HandleFunc("POST /api/library", l.member(l.handlePublish))
	mux.HandleFunc("DELETE /api/library/{id}", l.member(l.handleRemove))
}

func (l *Library) member(h memberHandler) http.HandlerFunc {
	return l.gate.wrap(h, maxAssetBody)
}

func (l *Library) handleList(w http.ResponseWriter, r *http.Request, member string) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	switch {
	case len(q) > maxLibraryQuery:
		writeError(w, http.StatusBadRequest, fmt.Sprintf("search is longer than %d characters", maxLibraryQuery))
		return
	case kind != "" && !libraryKinds[kind]:
		writeError(w, http.StatusBadRequest, "kind must be image, character, animate, tileset, sound, music or voice")
		return
	}
	items, err := l.list(q, kind)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the library")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (l *Library) handleGet(w http.ResponseWriter, r *http.Request, member string) {
	item, err := l.get(r.PathValue("id"))
	if errors.Is(err, os.ErrNotExist) {
		writeError(w, http.StatusNotFound, "no such asset in the library")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the library")
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (l *Library) handlePublish(w http.ResponseWriter, r *http.Request, member string) {
	var req struct {
		Kind        string         `json:"kind"`
		Name        string         `json:"name"`
		Description string         `json:"description"`
		Settings    map[string]any `json:"settings"`
		Game        string         `json:"game"`
		By          string         `json:"by"`
		Files       []LibraryFile  `json:"files"`
	}
	if !decode(w, r, &req) {
		return
	}
	req.Kind = strings.TrimSpace(req.Kind)
	req.Name = strings.TrimSpace(strings.ToLower(req.Name))
	req.Description = strings.TrimSpace(req.Description)
	req.Game = strings.TrimSpace(req.Game)
	req.By = strings.TrimSpace(req.By)

	switch {
	case !libraryKinds[req.Kind]:
		writeError(w, http.StatusBadRequest, "kind must be image, character, animate, tileset, sound, music or voice")
		return
	case !validLibraryName(req.Name):
		writeError(w, http.StatusBadRequest, "name should be lowercase letters, digits, - or _ (at most 60)")
		return
	case len(req.Description) > maxDescription:
		writeError(w, http.StatusBadRequest, fmt.Sprintf("description is longer than %d characters", maxDescription))
		return
	case len(req.Files) == 0:
		writeError(w, http.StatusBadRequest, "there are no files to share")
		return
	case len(req.Files) > maxLibraryFiles:
		writeError(w, http.StatusBadRequest, fmt.Sprintf("at most %d files", maxLibraryFiles))
		return
	}

	seen := map[string]bool{}
	for _, f := range req.Files {
		if !libraryFileName.MatchString(f.Name) || strings.Contains(f.Name, "..") {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("%q is not a plain file name", f.Name))
			return
		}
		if seen[f.Name] {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("two files are called %q", f.Name))
			return
		}
		seen[f.Name] = true
		if !libraryExts[strings.ToLower(filepath.Ext(f.Name))] {
			writeError(w, http.StatusBadRequest, "files must be .png, .wav, .ogg or .mp3")
			return
		}
		if len(f.Data) == 0 {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("%q is empty", f.Name))
			return
		}
	}

	item := LibraryItem{
		ID: l.newID(), Kind: req.Kind, Name: req.Name, Description: req.Description,
		Settings: req.Settings, By: req.By, Member: member, Game: req.Game,
		Created: l.clock().UTC().Truncate(time.Second),
	}
	for _, f := range req.Files {
		ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(f.Name)), ".")
		item.Files = append(item.Files, LibraryFile{Name: f.Name, Ext: ext, Data: f.Data})
	}
	if err := l.save(item); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save it")
		return
	}
	// the answer carries file names, not the files back
	out := item
	out.Files = nil
	for _, f := range item.Files {
		out.Files = append(out.Files, LibraryFile{Name: f.Name, Ext: f.Ext})
	}
	writeJSON(w, http.StatusOK, out)
}

func (l *Library) handleRemove(w http.ResponseWriter, r *http.Request, member string) {
	id := r.PathValue("id")
	item, err := l.get(id)
	if errors.Is(err, os.ErrNotExist) {
		writeError(w, http.StatusNotFound, "no such asset in the library")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the library")
		return
	}
	if item.Member != member {
		writeError(w, http.StatusForbidden, "only the member who shared it can remove it")
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := os.RemoveAll(l.dir(id)); err != nil {
		writeError(w, http.StatusInternalServerError, "could not remove it")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"removed": true})
}

func validLibraryName(name string) bool { return libraryNamePattern.MatchString(name) }

func (l *Library) newID() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return l.clock().Format("20060102-150405") + "-" + hex.EncodeToString(b)
}

func (l *Library) dir(id string) string { return filepath.Join(l.Dir, id) }

// save writes the entry's files and item.json as one folder, atomically.
func (l *Library) save(item LibraryItem) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	tmp, err := os.MkdirTemp(l.Dir, ".new-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	meta := item
	meta.Thumb = nil
	meta.Files = nil
	for _, f := range item.Files {
		if err := os.WriteFile(filepath.Join(tmp, f.Name), f.Data, 0o600); err != nil {
			return err
		}
		meta.Files = append(meta.Files, LibraryFile{Name: f.Name, Ext: f.Ext})
	}
	b, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tmp, "item.json"), append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, l.dir(item.ID))
}

// get loads one entry with its files.
func (l *Library) get(id string) (LibraryItem, error) {
	item, err := l.load(id)
	if err != nil {
		return LibraryItem{}, err
	}
	for i, f := range item.Files {
		b, err := os.ReadFile(filepath.Join(l.dir(id), f.Name))
		if err != nil {
			return LibraryItem{}, err
		}
		item.Files[i].Data = b
	}
	return item, nil
}

// load reads item.json, without the files.
func (l *Library) load(id string) (LibraryItem, error) {
	var item LibraryItem
	if !libraryIDPattern.MatchString(id) {
		return item, os.ErrNotExist
	}
	b, err := os.ReadFile(filepath.Join(l.dir(id), "item.json"))
	if err != nil {
		return item, err
	}
	if err := json.Unmarshal(b, &item); err != nil {
		return item, err
	}
	item.ID = id
	return item, nil
}

// list is the entries matching q and kind, best match first (newest first
// when q is empty), with a small preview picture.
func (l *Library) list(q, kind string) ([]LibraryItem, error) {
	entries, err := os.ReadDir(l.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return []LibraryItem{}, nil
	}
	if err != nil {
		return nil, err
	}
	tokens := searchTokens(q)
	hits := []libraryHit{}
	for _, e := range entries {
		if !e.IsDir() || !libraryIDPattern.MatchString(e.Name()) {
			continue
		}
		item, err := l.load(e.Name())
		if err != nil {
			continue // a half-written or old entry: keep the rest usable
		}
		if kind != "" && item.Kind != kind {
			continue
		}
		score := libraryScore(item, tokens)
		if score == 0 {
			continue
		}
		item.Thumb = l.thumb(item)
		hits = append(hits, libraryHit{item: item, score: score})
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		if !hits[i].item.Created.Equal(hits[j].item.Created) {
			return hits[i].item.Created.After(hits[j].item.Created)
		}
		return hits[i].item.ID > hits[j].item.ID
	})
	items := make([]LibraryItem, len(hits))
	for i, h := range hits {
		items[i] = h.item
	}
	return items, nil
}

// libraryHit is one search result and how well it matched.
type libraryHit struct {
	item  LibraryItem
	score int
}

// searchTokens splits a query into words, lowercased, so "Top-Down knight"
// is the same search as "knight top down".
func searchTokens(q string) []string {
	seen := map[string]bool{}
	tokens := []string{}
	for _, t := range searchWords(q) {
		if seen[t] {
			continue
		}
		seen[t] = true
		tokens = append(tokens, t)
	}
	return tokens
}

// searchWords is every word of s, lowercased, with punctuation as a break.
func searchWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// libraryScore ranks an entry against the query's tokens: 0 when any token
// matches nothing, higher for a name hit than for a description or author.
// Every token must match somewhere, so more words narrow the search.
func libraryScore(item LibraryItem, tokens []string) int {
	if len(tokens) == 0 {
		return 1
	}
	name := strings.ToLower(item.Name)
	kind := strings.ToLower(item.Kind)
	desc := strings.ToLower(item.Description)
	by := strings.ToLower(item.By)
	game := strings.ToLower(item.Game)
	var extra strings.Builder
	for k, v := range item.Settings {
		extra.WriteString(strings.ToLower(k))
		extra.WriteByte(' ')
		extra.WriteString(strings.ToLower(fmt.Sprint(v)))
		extra.WriteByte(' ')
	}
	for _, f := range item.Files {
		extra.WriteString(strings.ToLower(f.Name))
		extra.WriteByte(' ')
	}
	extraText := extra.String()

	score := 0
	for _, t := range tokens {
		best := 0
		switch {
		case name == t:
			best = 120
		case strings.HasPrefix(name, t):
			best = 90
		case hasWordPrefix(name, t):
			best = 70
		case strings.Contains(name, t):
			best = 50
		case kind == t:
			best = 40
		case hasWordPrefix(kind, t):
			best = 35
		case strings.Contains(desc, t):
			best = 20
		case strings.Contains(by, t):
			best = 12
		case strings.Contains(game, t):
			best = 12
		case strings.Contains(extraText, t):
			best = 6
		}
		if best == 0 {
			return 0
		}
		score += best
	}
	// the whole query as one phrase in the name is a strong signal
	if phrase := strings.Join(tokens, " "); len(tokens) > 1 && strings.Contains(name, phrase) {
		score += 60
	}
	return score
}

// hasWordPrefix reports whether any word of field starts with prefix.
func hasWordPrefix(field, prefix string) bool {
	for _, w := range searchWords(field) {
		if strings.HasPrefix(w, prefix) {
			return true
		}
	}
	return false
}

// thumb is the first picture of an entry, if it is small enough for a grid.
func (l *Library) thumb(item LibraryItem) []byte {
	for _, f := range item.Files {
		if strings.EqualFold(filepath.Ext(f.Name), ".png") {
			b, err := os.ReadFile(filepath.Join(l.dir(item.ID), f.Name))
			if err == nil && len(b) <= maxThumb {
				return b
			}
			return nil
		}
	}
	return nil
}
