package server

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Packs is the studio's catalog of third-party asset packs. The catalog
// itself is text: one JSON file per pack with where it came from, its
// license, the archive's URL and hash, and the files to take from it. The
// files themselves are fetched from the publisher once, when a member first
// adds the pack, and kept in a cache so the rest of the studio gets them
// from here.
//
// Whoever runs the server curates the catalog (collab-server packs);
// members can only read. There is no upload route.
type Packs struct {
	Auth MemberAuth
	dir  string

	mu      sync.Mutex
	packs   map[string]*Pack
	scanned time.Time
	version string

	cacheMu sync.Mutex // one fetch at a time

	// HTTP fetches the publisher's archive; tests swap it out.
	HTTP *http.Client

	gate  *memberGate
	clock func() time.Time
}

// Pack is one third-party asset pack. The catalog stores everything but
// digest; List leaves Files out and reports FileCount and Bytes instead.
type Pack struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	Kind          string     `json:"kind"`
	Author        string     `json:"author"`
	License       string     `json:"license"`
	Source        string     `json:"source"`                   // the pack's page, for credit
	Archive       string     `json:"archive"`                  // the zip to download
	SHA256        string     `json:"sha256"`                   // of that zip
	ArchivePrefix string     `json:"archive_prefix,omitempty"` // folder inside the zip
	Description   string     `json:"description,omitempty"`
	Tags          []string   `json:"tags,omitempty"`
	Added         time.Time  `json:"added,omitempty"`
	Files         []PackFile `json:"files,omitempty"`
	FileCount     int        `json:"file_count,omitempty"`
	Bytes         int64      `json:"bytes,omitempty"`
	Thumb         []byte     `json:"thumb,omitempty"`

	digest string // of the catalog file; changes the catalog version
}

// PackFile is one file taken from the archive, named relative to the pack
// folder with forward slashes.
type PackFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// PackKinds are the kinds the picker groups packs by, each mapped to a
// game folder by the app.
var PackKinds = []string{"tiles", "sprites", "ui", "sfx", "music"}

var packKind = func() map[string]bool {
	m := map[string]bool{}
	for _, k := range PackKinds {
		m[k] = true
	}
	return m
}()

// packExts are the files a pack may hold: the four types a game uses, plus
// the license and readme text that travels with them.
var packExts = map[string]bool{
	".png": true, ".wav": true, ".ogg": true, ".mp3": true,
	".txt": true, ".md": true,
}

// PackFileAllowed reports whether name is a file type a pack may hold.
func PackFileAllowed(name string) bool {
	return packExts[strings.ToLower(path.Ext(name))]
}

// packLicenses normalises the licenses allowed in the catalog. Only terms
// that let every member use and share the art go in.
var packLicenses = map[string]string{
	"cc0":        "CC0-1.0",
	"cc0-1.0":    "CC0-1.0",
	"cc-by-3.0":  "CC-BY-3.0",
	"cc-by-4.0":  "CC-BY-4.0",
	"oga-by-3.0": "OGA-BY-3.0",
	"mit":        "MIT",
}

const (
	maxPackFiles       = 200
	maxPackBytes       = 64 << 20
	maxPackThumb       = 64 << 10
	maxPackDescription = 1000
	maxPackArchive     = 128 << 20 // the zip can be larger than what we keep
	maxPackBody        = 1 << 20   // the member routes are reads
	cacheMarker        = ".ready"
)

var packID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// CheckPackID accepts lowercase ids like "kenney-platformer".
func CheckPackID(id string) error {
	if !packID.MatchString(id) {
		return fmt.Errorf("the pack id %q should be lowercase letters, digits, - or _ (like kenney-platformer), at most 64", id)
	}
	return nil
}

// OpenPacks indexes the catalog under dir, which may not exist yet. auth may
// be nil for the admin commands, which never serve requests.
func OpenPacks(auth MemberAuth, dir string) (*Packs, error) {
	p := &Packs{
		Auth: auth, dir: dir, packs: map[string]*Pack{}, clock: time.Now,
		HTTP: &http.Client{Timeout: 5 * time.Minute},
	}
	p.gate = newMemberGate(auth)
	p.gate.clock = func() time.Time { return p.clock() }
	if err := p.scan(); err != nil {
		return nil, err
	}
	return p, nil
}

// Dir is where the catalog and the cache live.
func (p *Packs) Dir() string { return p.dir }

func (p *Packs) cacheDir(id string) string { return filepath.Join(p.dir, "cache", id) }

// scan re-reads the catalog files, but only when the root has changed since
// the last look, so a running server sees packs added by the collab-server
// command without watching files.
func (p *Packs) scan() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	st, err := os.Stat(p.dir)
	if errors.Is(err, os.ErrNotExist) {
		p.packs = map[string]*Pack{}
		p.version = emptyCatalogVersion()
		p.scanned = time.Time{}
		return nil
	}
	if err != nil {
		return err
	}
	if !p.scanned.IsZero() && st.ModTime().Equal(p.scanned) {
		return nil
	}
	return p.scanLocked()
}

// rescan re-reads the catalog now, for changes this process made itself: the
// root's modification time may be too coarse to notice them.
func (p *Packs) rescan() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.scanLocked()
}

func (p *Packs) scanLocked() error {
	entries, err := os.ReadDir(p.dir)
	if err != nil {
		return err
	}
	packs := map[string]*Pack{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".json")
		if !packID.MatchString(id) {
			continue
		}
		pack, err := readCatalog(filepath.Join(p.dir, e.Name()), id)
		if err != nil {
			// a half-written or hand-broken entry must not take the whole
			// catalog down
			log.Printf("packs: skipping %s: %v", e.Name(), err)
			continue
		}
		packs[id] = pack
	}
	p.packs = packs
	p.version = catalogVersion(packs)
	if st, err := os.Stat(p.dir); err == nil {
		p.scanned = st.ModTime()
	}
	return nil
}

func readCatalog(name, id string) (*Pack, error) {
	b, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	var pack Pack
	if err := json.Unmarshal(b, &pack); err != nil {
		return nil, fmt.Errorf("pack.json: %v", err)
	}
	if pack.ID != "" && pack.ID != id {
		return nil, fmt.Errorf("the id %q does not match the file name %q", pack.ID, id+".json")
	}
	pack.ID = id
	if err := normalizePack(&pack); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(b)
	pack.digest = hex.EncodeToString(sum[:])
	return &pack, nil
}

// normalizePack trims and checks the metadata every catalog entry must
// carry, and computes FileCount and Bytes from Files.
func normalizePack(pack *Pack) error {
	pack.ID = strings.TrimSpace(pack.ID)
	pack.Name = strings.TrimSpace(pack.Name)
	pack.Kind = strings.ToLower(strings.TrimSpace(pack.Kind))
	pack.Author = strings.TrimSpace(pack.Author)
	pack.License = strings.TrimSpace(pack.License)
	pack.Source = strings.TrimSpace(pack.Source)
	pack.Archive = strings.TrimSpace(pack.Archive)
	pack.SHA256 = strings.ToLower(strings.TrimSpace(pack.SHA256))
	pack.Description = strings.TrimSpace(pack.Description)

	if err := CheckPackID(pack.ID); err != nil {
		return err
	}
	if pack.Name == "" {
		return fmt.Errorf("the pack needs a name")
	}
	if !packKind[pack.Kind] {
		return fmt.Errorf("kind should be one of %s, not %q", strings.Join(PackKinds, ", "), pack.Kind)
	}
	if pack.Author == "" {
		return fmt.Errorf("the pack needs an author")
	}
	license, ok := packLicenses[strings.ToLower(strings.NewReplacer("_", "-", " ", "-").Replace(pack.License))]
	if !ok {
		return fmt.Errorf("license %q is not one of %s", pack.License, strings.Join(allowedLicenses(), ", "))
	}
	pack.License = license
	if pack.Source == "" {
		return fmt.Errorf("the pack needs a source link")
	}
	if err := checkLink("source", pack.Source); err != nil {
		return err
	}
	if pack.Archive == "" {
		return fmt.Errorf("the pack needs an archive link")
	}
	if err := checkLink("archive", pack.Archive); err != nil {
		return err
	}
	if len(pack.SHA256) != 64 {
		return fmt.Errorf("sha256 should be 64 hex characters")
	}
	if _, err := hex.DecodeString(pack.SHA256); err != nil {
		return fmt.Errorf("sha256 should be 64 hex characters")
	}
	if len(pack.Description) > maxPackDescription {
		return fmt.Errorf("the description is longer than %d characters", maxPackDescription)
	}

	prefix := strings.ReplaceAll(strings.TrimSpace(pack.ArchivePrefix), `\`, "/")
	prefix = strings.Trim(prefix, "/")
	if prefix != "" {
		if strings.Contains(prefix, ":") || strings.Contains(prefix, "..") {
			return fmt.Errorf("archive_prefix %q should be a plain folder inside the zip", pack.ArchivePrefix)
		}
		prefix += "/"
	}
	pack.ArchivePrefix = prefix

	if len(pack.Files) == 0 {
		return fmt.Errorf("the pack needs at least one file")
	}
	if len(pack.Files) > maxPackFiles {
		return fmt.Errorf("a pack can hold at most %d files", maxPackFiles)
	}
	seen := map[string]bool{}
	var total int64
	for i := range pack.Files {
		name, err := safeRelPath(pack.Files[i].Path)
		if err != nil {
			return err
		}
		pack.Files[i].Path = name
		if seen[name] {
			return fmt.Errorf("two files are called %q", name)
		}
		seen[name] = true
		if !packExts[strings.ToLower(path.Ext(name))] {
			return fmt.Errorf("%s: a pack holds .png, .wav, .ogg, .mp3, .txt or .md files", name)
		}
		if pack.Files[i].Size < 0 {
			return fmt.Errorf("%s has a negative size", name)
		}
		total += pack.Files[i].Size
		if total > maxPackBytes {
			return fmt.Errorf("a pack can be at most %d MB", maxPackBytes>>20)
		}
	}
	pack.FileCount, pack.Bytes = len(pack.Files), total

	if len(pack.Thumb) > maxPackThumb {
		return fmt.Errorf("the preview picture is larger than %d KB", maxPackThumb>>10)
	}

	seenTag := map[string]bool{}
	tags := pack.Tags[:0]
	for _, tag := range pack.Tags {
		tag = strings.ToLower(strings.TrimSpace(tag))
		if tag == "" || seenTag[tag] {
			continue
		}
		if len(tag) > 32 {
			return fmt.Errorf("the tag %q is longer than 32 characters", tag)
		}
		seenTag[tag] = true
		tags = append(tags, tag)
		if len(tags) == 20 {
			break
		}
	}
	pack.Tags = tags
	return nil
}

func checkLink(field, link string) error {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("the %s %q should be an http(s) link", field, link)
	}
	return nil
}

// safeRelPath accepts a clean, game-relative path with no way out of the
// pack folder.
func safeRelPath(name string) (string, error) {
	raw := strings.ReplaceAll(strings.TrimSpace(name), `\`, "/")
	clean := path.Clean(raw)
	if clean == "" || clean == "." || clean != raw || strings.HasPrefix(clean, "/") ||
		strings.Contains(clean, ":") || clean == ".." || strings.EqualFold(clean, "library.json") || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("%q is not a plain file name", name)
	}
	return clean, nil
}

func allowedLicenses() []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(packLicenses))
	for _, l := range packLicenses {
		if seen[l] {
			continue
		}
		seen[l] = true
		out = append(out, l)
	}
	sort.Strings(out)
	return out
}

// List returns every pack, in name order, optionally narrowed by q (matches
// the name, id, description, author or tags) and tag.
func (p *Packs) List(q, tag string) []Pack {
	packs, _ := p.index(q, tag)
	return packs
}

// index returns the list and the version it belongs to, read together so a
// change between the two cannot mix an old list with a new version.
func (p *Packs) index(q, tag string) ([]Pack, string) {
	_ = p.scan()
	q, tag = strings.ToLower(strings.TrimSpace(q)), strings.ToLower(strings.TrimSpace(tag))

	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]Pack, 0, len(p.packs))
	for _, pack := range p.packs {
		hasTag := tag == ""
		for _, t := range pack.Tags {
			if strings.ToLower(t) == tag {
				hasTag = true
			}
		}
		if !hasTag {
			continue
		}
		if q != "" {
			hay := strings.ToLower(strings.Join([]string{pack.ID, pack.Name, pack.Author, pack.Description, strings.Join(pack.Tags, " ")}, " "))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		s := *pack
		s.Files = nil
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID < out[j].ID
	})
	return out, p.version
}

// Version changes when any catalog entry changes, so the app can keep a
// cached index and fetch only when it is stale.
func (p *Packs) Version() string {
	_ = p.scan()
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.version
}

// Get returns one pack with its file list.
func (p *Packs) Get(id string) (Pack, bool) {
	_ = p.scan()
	p.mu.Lock()
	defer p.mu.Unlock()
	pack, ok := p.packs[id]
	if !ok {
		return Pack{}, false
	}
	return *pack, true
}

// Cached says whether a pack's files are on this server already.
func (p *Packs) Cached(id string) bool {
	pack, ok := p.Get(id)
	if !ok {
		return false
	}
	return p.cacheReady(pack.ID, pack.SHA256)
}

// OpenFile opens one file of a pack, fetching the pack from its publisher
// first when this server has not cached it yet.
func (p *Packs) OpenFile(id, name string) (*os.File, os.FileInfo, error) {
	pack, ok := p.Get(id)
	if !ok {
		return nil, nil, os.ErrNotExist
	}
	clean, err := safeRelPath(name)
	if err != nil {
		return nil, nil, os.ErrNotExist
	}
	if !packHasFile(pack, clean) {
		return nil, nil, os.ErrNotExist
	}
	if err := p.ensureCached(pack); err != nil {
		return nil, nil, err
	}
	target := filepath.Join(p.cacheDir(id), filepath.FromSlash(clean))
	if !insideDir(p.cacheDir(id), target) {
		return nil, nil, os.ErrNotExist
	}
	f, err := os.Open(target)
	if errors.Is(err, os.ErrNotExist) {
		// the cache was evicted or damaged: fetch it once more
		_ = os.RemoveAll(p.cacheDir(id))
		if err := p.ensureCached(pack); err != nil {
			return nil, nil, err
		}
		f, err = os.Open(target)
	}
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

func packHasFile(pack Pack, name string) bool {
	for _, f := range pack.Files {
		if f.Path == name {
			return true
		}
	}
	return false
}

func insideDir(dir, target string) bool {
	rel, err := filepath.Rel(dir, target)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// AddCatalog checks a catalog entry and writes it. It does not fetch the
// archive; remove replace to update an existing id. A cache made from a
// different archive is dropped.
func (p *Packs) AddCatalog(pack Pack, replace bool) error {
	if err := normalizePack(&pack); err != nil {
		return err
	}
	if err := os.MkdirAll(p.dir, 0o755); err != nil {
		return err
	}
	name := filepath.Join(p.dir, pack.ID+".json")
	if _, err := os.Stat(name); err == nil && !replace {
		return fmt.Errorf("pack %q is already in the catalog: pass --replace to update it", pack.ID)
	}
	old, hadOld := p.Get(pack.ID)
	if pack.Added.IsZero() {
		pack.Added = p.clock().UTC().Truncate(time.Second)
	}
	b, err := json.MarshalIndent(pack, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(p.dir, ".catalog-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, name); err != nil {
		return err
	}
	if hadOld && old.SHA256 != pack.SHA256 {
		_ = os.RemoveAll(p.cacheDir(pack.ID))
	}
	return p.rescan()
}

// RemovePack deletes a catalog entry and its cached files.
func (p *Packs) RemovePack(id string) error {
	if err := CheckPackID(id); err != nil {
		return err
	}
	name := filepath.Join(p.dir, id+".json")
	if _, err := os.Stat(name); err != nil {
		return fmt.Errorf("no pack %q", id)
	}
	if err := os.Remove(name); err != nil {
		return err
	}
	_ = os.RemoveAll(p.cacheDir(id))
	return p.rescan()
}

// Warm downloads a pack and fills the cache now, instead of waiting for the
// first member to add it. It returns the pack as catalogued.
func (p *Packs) Warm(id string) (Pack, error) {
	pack, ok := p.Get(id)
	if !ok {
		return Pack{}, fmt.Errorf("no pack %q", id)
	}
	if err := p.ensureCached(pack); err != nil {
		return Pack{}, err
	}
	return pack, nil
}

func (p *Packs) cacheReady(id, sha string) bool {
	b, err := os.ReadFile(filepath.Join(p.cacheDir(id), cacheMarker))
	return err == nil && strings.TrimSpace(string(b)) == sha
}

// ensureCached makes this server hold the pack's files, downloading the
// archive once and keeping only the catalogued files.
func (p *Packs) ensureCached(pack Pack) error {
	if p.cacheReady(pack.ID, pack.SHA256) {
		return nil
	}
	p.cacheMu.Lock()
	defer p.cacheMu.Unlock()
	if p.cacheReady(pack.ID, pack.SHA256) {
		return nil
	}
	if err := os.MkdirAll(filepath.Join(p.dir, "cache"), 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Join(p.dir, "cache"), ".fetch-"+pack.ID+"-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := p.fetchPack(pack, tmp); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tmp, cacheMarker), []byte(pack.SHA256+"\n"), 0o644); err != nil {
		return err
	}
	dest := p.cacheDir(pack.ID)
	backup := dest + ".old-" + strconv.FormatInt(p.clock().UnixNano(), 36)
	if _, err := os.Stat(dest); err == nil {
		if err := os.Rename(dest, backup); err != nil {
			return err
		}
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Rename(backup, dest)
		return err
	}
	_ = os.RemoveAll(backup)
	return nil
}

func (p *Packs) client() *http.Client {
	if p.HTTP != nil {
		return p.HTTP
	}
	return http.DefaultClient
}

func (p *Packs) fetchPack(pack Pack, dest string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pack.Archive, nil)
	if err != nil {
		return fmt.Errorf("the pack's archive link %q is not usable", pack.Archive)
	}
	req.Header.Set("User-Agent", "collab-server")
	resp, err := p.client().Do(req)
	if err != nil {
		return fmt.Errorf("could not download the pack from %s: %v", linkHost(pack.Archive), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the pack's download link at %s answered %s; ask whoever runs the server to update the catalog",
			linkHost(pack.Archive), resp.Status)
	}
	if resp.ContentLength > maxPackArchive {
		return fmt.Errorf("the pack archive is larger than %d MB", maxPackArchive>>20)
	}
	tmp, err := os.CreateTemp("", "collab-pack-*.zip")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)

	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(resp.Body, maxPackArchive+1))
	if err != nil {
		tmp.Close()
		return fmt.Errorf("reading the pack archive: %v", err)
	}
	if n > maxPackArchive {
		tmp.Close()
		return fmt.Errorf("the pack archive is larger than %d MB", maxPackArchive>>20)
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != pack.SHA256 {
		return fmt.Errorf("the pack at %s has changed since it was catalogued; ask whoever runs the server to refresh it", linkHost(pack.Archive))
	}
	zr, err := zip.OpenReader(name)
	if err != nil {
		return fmt.Errorf("the pack archive is not a zip file: %v", err)
	}
	defer zr.Close()
	return extractPack(zr, pack, dest)
}

func linkHost(link string) string {
	if u, err := url.Parse(link); err == nil && u.Host != "" {
		return u.Host
	}
	return link
}

// extractPack writes only the catalogued files from the zip, checking each
// against its recorded size.
func extractPack(zr *zip.ReadCloser, pack Pack, dest string) error {
	want := map[string]PackFile{}
	for _, f := range pack.Files {
		want[pack.ArchivePrefix+f.Path] = f
	}
	seen := map[string]bool{}
	for _, zf := range zr.File {
		name := strings.ReplaceAll(strings.TrimPrefix(zf.Name, "./"), `\`, "/")
		mf, ok := want[name]
		if !ok || seen[name] || zf.FileInfo().IsDir() {
			continue
		}
		target := filepath.Join(dest, filepath.FromSlash(mf.Path))
		if !insideDir(dest, target) {
			return fmt.Errorf("the pack archive has a path outside the pack: %s", name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := zf.Open()
		if err != nil {
			return fmt.Errorf("reading %s from the archive: %v", name, err)
		}
		out, err := os.Create(target)
		if err != nil {
			rc.Close()
			return err
		}
		n, copyErr := io.Copy(out, io.LimitReader(rc, mf.Size+1))
		rc.Close()
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if n != mf.Size {
			return fmt.Errorf("the pack's %s is a different size than catalogued; ask whoever runs the server to refresh it", mf.Path)
		}
		seen[name] = true
	}
	for name := range want {
		if !seen[name] {
			return fmt.Errorf("the pack archive does not contain %s; ask whoever runs the server to refresh the catalog", name)
		}
	}
	return nil
}

func catalogVersion(packs map[string]*Pack) string {
	ids := make([]string, 0, len(packs))
	for id := range packs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	h := sha256.New()
	for _, id := range ids {
		fmt.Fprintf(h, "%s\x00%s\x00", id, packs[id].digest)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func emptyCatalogVersion() string {
	h := sha256.Sum256(nil)
	return hex.EncodeToString(h[:])[:16]
}

func (p *Packs) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/packs", p.member(p.handleList))
	mux.HandleFunc("GET /api/packs/{id}", p.member(p.handlePack))
	mux.HandleFunc("GET /api/packs/{id}/files/{path...}", p.member(p.handleFile))
}

// member lets only studio members through, like the other asset routes.
func (p *Packs) member(h memberHandler) http.HandlerFunc {
	return p.gate.wrap(h, maxPackBody)
}

func (p *Packs) handleList(w http.ResponseWriter, r *http.Request, member string) {
	packs, version := p.index(r.URL.Query().Get("q"), r.URL.Query().Get("tag"))
	if since := r.URL.Query().Get("since"); since != "" && since == version {
		writeJSON(w, http.StatusOK, map[string]any{"version": version, "unchanged": true})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version": version,
		"packs":   packs,
	})
}

func (p *Packs) handlePack(w http.ResponseWriter, r *http.Request, member string) {
	pack, ok := p.Get(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "no such asset pack")
		return
	}
	writeJSON(w, http.StatusOK, pack)
}

func (p *Packs) handleFile(w http.ResponseWriter, r *http.Request, member string) {
	f, info, err := p.OpenFile(r.PathValue("id"), r.PathValue("path"))
	if errors.Is(err, os.ErrNotExist) {
		writeError(w, http.StatusNotFound, "no such file")
		return
	}
	if err != nil {
		log.Printf("packs: %s/%s: %v", r.PathValue("id"), r.PathValue("path"), err)
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	defer f.Close()
	w.Header().Set("Content-Length", fmt.Sprint(info.Size()))
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}
