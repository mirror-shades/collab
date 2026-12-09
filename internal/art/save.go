package art

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Root is where generated art goes, inside the game.
const Root = "assets/generated"

// Folder is the subfolder of Root for each kind.
var Folder = map[string]string{
	"image":     "images",
	"character": "characters",
	"animate":   "animations",
	"tileset":   "tilesets",
	"sound":     "sounds",
	"music":     "music",
	"voice":     "voices",
}

// Audio reports whether kind is sound rather than pictures.
func Audio(kind string) bool { return kind == "sound" || kind == "music" || kind == "voice" }

// AudioExts are the sound files the app handles, as Godot imports them.
var AudioExts = []string{".wav", ".ogg", ".mp3"}

var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,59}$`)

// CheckName accepts lowercase names like "knight" or "grass_to_water".
func CheckName(name string) error {
	if !validName.MatchString(name) {
		return fmt.Errorf("the name %q should be lowercase letters, digits, - or _ (like knight or grass_water), at most 60", name)
	}
	return nil
}

// Record is asset.json: enough to see where the art came from, and to make
// it again or make more like it.
type Record struct {
	Kind        string          `json:"kind"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Settings    map[string]any  `json:"settings,omitempty"`
	Command     []string        `json:"command"`
	By          string          `json:"by,omitempty"`
	Created     time.Time       `json:"created"`
	Job         string          `json:"job,omitempty"`
	Files       []string        `json:"files"`
	PixelLab    json.RawMessage `json:"pixellab,omitempty"` // the API's answer, images replaced by file names
}

// Dir is the folder an asset of kind and name is saved in.
func Dir(gameDir, kind, name string) string {
	return filepath.Join(gameDir, filepath.FromSlash(Root), Folder[kind], name)
}

// Save writes res's images and asset.json to Dir(kind, name). It refuses
// to touch an existing folder unless replace is set, and swaps the folder
// in whole, so a failure never leaves half an asset.
func Save(gameDir string, rec Record, res *Result, replace bool) (dir string, err error) {
	if Folder[rec.Kind] == "" {
		return "", fmt.Errorf("unknown kind %q", rec.Kind)
	}
	if err := CheckName(rec.Name); err != nil {
		return "", err
	}
	dir = Dir(gameDir, rec.Kind, rec.Name)
	if _, err := os.Stat(dir); err == nil && !replace {
		return "", fmt.Errorf("%s already exists: pick another name, or add --replace to make it again",
			filepath.ToSlash(rel(gameDir, dir)))
	}
	return dir, SaveTo(dir, rec, res)
}

// SaveTo writes res's images and asset.json into dir, replacing whatever
// is there, as one swap.
func SaveTo(dir string, rec Record, res *Result) error {
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(parent, "."+rec.Name+"-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp) // gone after the rename; cleans up on failure

	names := fileNames(rec.Kind, res.Images)
	rename := map[string]string{}
	rec.Files = nil
	for i, im := range res.Images {
		ext := im.Ext
		if ext == "" {
			ext = "png"
		}
		f := names[i] + "." + ext
		if err := os.WriteFile(filepath.Join(tmp, f), im.PNG, 0o644); err != nil {
			return err
		}
		rename[im.Name] = f
		rec.Files = append(rec.Files, f)
	}
	sort.Strings(rec.Files)
	rec.PixelLab = renameImages(res.Data, rename)
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tmp, "asset.json"), append(b, '\n'), 0o644); err != nil {
		return err
	}

	old := tmp + ".old"
	if err := os.Rename(dir, old); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("could not move the old %s aside (is it open somewhere?): %v", rec.Name, err)
	}
	if err := os.Rename(tmp, dir); err != nil {
		_ = os.Rename(old, dir)
		return err
	}
	_ = os.RemoveAll(old)
	return nil
}

var frameName = regexp.MustCompile(`^images-(\d+)$`)
var unsafeChars = regexp.MustCompile(`[^a-z0-9_-]+`)

// fileNames picks readable, unique file names: frame-00 for animation
// frames, the direction for a character's views, the name otherwise.
func fileNames(kind string, images []Image) []string {
	out := make([]string, len(images))
	seen := map[string]bool{}
	for i, im := range images {
		n := strings.ToLower(im.Name)
		if m := frameName.FindStringSubmatch(n); m != nil {
			switch kind {
			case "animate":
				n = "frame-" + m[1]
			default:
				n = kind + "-" + m[1]
			}
		}
		n = strings.Trim(unsafeChars.ReplaceAllString(n, "-"), "-")
		if n == "" || n == "asset" {
			n = kind
		}
		base := n
		for k := 2; seen[n]; k++ {
			n = fmt.Sprintf("%s-%d", base, k)
		}
		seen[n] = true
		out[i] = n
	}
	return out
}

// renameImages points the {"image": name} markers the server left in its
// data at the files they were saved as.
func renameImages(data json.RawMessage, files map[string]string) json.RawMessage {
	if len(data) == 0 {
		return nil
	}
	var v any
	if json.Unmarshal(data, &v) != nil {
		return data
	}
	var walk func(any) any
	walk = func(v any) any {
		switch t := v.(type) {
		case map[string]any:
			if name, ok := t["image"].(string); ok && len(t) == 1 {
				if f, ok := files[name]; ok {
					return map[string]any{"file": f}
				}
			}
			// signed download links expire and point at the studio's
			// Pixel Lab storage: the files themselves are what's kept
			delete(t, "rotation_urls")
			for k, x := range t {
				t[k] = walk(x)
			}
		case []any:
			for i, x := range t {
				t[i] = walk(x)
			}
		}
		return v
	}
	b, err := json.Marshal(walk(v))
	if err != nil {
		return data
	}
	return b
}

// FindGame returns the game folder around dir: the nearest folder with a
// project.godot or a .git in it.
func FindGame(dir string) (string, bool) {
	for d := dir; ; {
		for _, marker := range []string{"project.godot", ".git"} {
			if _, err := os.Stat(filepath.Join(d, marker)); err == nil {
				return d, true
			}
		}
		up := filepath.Dir(d)
		if up == d {
			return "", false
		}
		d = up
	}
}

// Inside reports whether path is inside dir.
func Inside(dir, path string) bool {
	r, err := filepath.Rel(dir, path)
	return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) && !filepath.IsAbs(r)
}

func rel(base, p string) string {
	if r, err := filepath.Rel(base, p); err == nil {
		return r
	}
	return p
}
