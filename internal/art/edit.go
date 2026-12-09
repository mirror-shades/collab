package art

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Editing changes existing pictures from a sentence ("make the cape
// blue"). All of a piece's pictures go in one request, so a character's
// views or an animation's frames change alike; the results keep the
// pictures' names.

// Picture is one picture to edit.
type Picture struct {
	Name string // file name without .png
	PNG  []byte
}

// LoadPictures reads what to edit: one PNG, or every PNG in a folder (a
// character, an animation). kind is the folder's asset.json kind, or
// "image".
func LoadPictures(path string) (pics []Picture, kind string, err error) {
	kind = "image"
	st, err := os.Stat(path)
	if err != nil {
		return nil, "", err
	}
	dir, files := path, []string{}
	if st.IsDir() {
		entries, err := os.ReadDir(path)
		if err != nil {
			return nil, "", err
		}
		for _, e := range entries {
			if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".png") {
				files = append(files, e.Name())
			}
		}
		sort.Strings(files)
	} else {
		dir, files = filepath.Dir(path), []string{filepath.Base(path)}
	}
	if b, err := os.ReadFile(filepath.Join(dir, "asset.json")); err == nil {
		var rec Record
		if json.Unmarshal(b, &rec) == nil && Folder[rec.Kind] != "" {
			kind = rec.Kind
		}
	}
	if len(files) == 0 {
		return nil, "", fmt.Errorf("no PNG pictures in %s", path)
	}
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			return nil, "", err
		}
		pics = append(pics, Picture{Name: strings.TrimSuffix(f, filepath.Ext(f)), PNG: b})
	}
	return pics, kind, nil
}

// EditBody is the server's edit request for pics.
func EditBody(game, change string, pics []Picture) map[string]any {
	imgs := make([][]byte, len(pics))
	for i, p := range pics {
		imgs[i] = p.PNG
	}
	return map[string]any{
		"game": game, "description": change, "images": imgs,
		// keep a see-through background see-through
		"no_background": Transparent(pics[0].PNG),
	}
}

// Transparent reports whether a PNG's corner is see-through.
func Transparent(b []byte) bool {
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return false
	}
	r := img.Bounds()
	_, _, _, a := img.At(r.Min.X, r.Min.Y).RGBA()
	return a < 0xffff
}

// NameEdited gives the edited pictures the names of the ones they came
// from, when Pixel Lab sent one back for each.
func NameEdited(res *Result, names []string) {
	if len(res.Images) != len(names) {
		return
	}
	for i := range res.Images {
		res.Images[i].Name = names[i]
	}
	res.Data = nil // its markers name the old images
}
