package pixellab

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Named is one image of a result, named after where it sat in the
// response ("image", "images-03", "south").
type Named struct {
	Name string
	PNG  []byte
}

// Extract finds every Base64Image in a response, wherever it is, and
// returns them with the response itself, each image replaced by
// {"image": "<name>"}. The result shapes differ per endpoint and are not
// all documented, so this does not assume one: whatever else the response
// says (tileset corner metadata, for one) stays readable next to the files.
func Extract(raw json.RawMessage) ([]Named, json.RawMessage, error) {
	if len(raw) == 0 {
		return nil, nil, nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, nil, err
	}
	var out []Named
	seen := map[string]int{}
	var walk func(v any, path []string) (any, error)
	walk = func(v any, path []string) (any, error) {
		switch t := v.(type) {
		case map[string]any:
			if s, ok := t["base64"].(string); ok && s != "" {
				b, err := Decode(s)
				if err != nil {
					return nil, fmt.Errorf("%s: %v", strings.Join(path, "."), err)
				}
				name := strings.Join(path, "-")
				if name == "" {
					name = "image"
				}
				if n := seen[name]; n > 0 {
					name = fmt.Sprintf("%s-%d", name, n)
				}
				seen[name]++
				out = append(out, Named{Name: name, PNG: b})
				return map[string]any{"image": name}, nil
			}
			keys := make([]string, 0, len(t))
			for k := range t {
				keys = append(keys, k)
			}
			sort.Strings(keys) // stable names whatever the map order
			for _, k := range keys {
				nv, err := walk(t[k], append(path, k))
				if err != nil {
					return nil, err
				}
				t[k] = nv
			}
			return t, nil
		case []any:
			for i := range t {
				nv, err := walk(t[i], append(path, fmt.Sprintf("%02d", i)))
				if err != nil {
					return nil, err
				}
				t[i] = nv
			}
			return t, nil
		}
		return v, nil
	}
	stripped, err := walk(v, nil)
	if err != nil {
		return nil, nil, err
	}
	b, err := json.Marshal(stripped)
	return out, b, err
}

// RotationURLs reads a character's per-direction image links, from
// GET /characters/{id}: a map of direction to URL, or nothing until done.
func RotationURLs(character json.RawMessage) map[string]string {
	var c struct {
		RotationURLs any `json:"rotation_urls"`
	}
	if json.Unmarshal(character, &c) != nil {
		return nil
	}
	out := map[string]string{}
	switch t := c.RotationURLs.(type) {
	case map[string]any:
		for dir, u := range t {
			if s, ok := u.(string); ok && s != "" {
				out[dir] = s
			}
		}
	case []any:
		for i, item := range t {
			switch it := item.(type) {
			case string:
				out[fmt.Sprintf("rotation-%02d", i)] = it
			case map[string]any:
				dir, _ := it["direction"].(string)
				u, _ := it["url"].(string)
				if dir == "" {
					dir = fmt.Sprintf("rotation-%02d", i)
				}
				if u != "" {
					out[dir] = u
				}
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
