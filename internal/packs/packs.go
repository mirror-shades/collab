// Package packs is the app's side of the studio's third-party asset
// catalog: it lists the free packs collab-server keeps and downloads their
// files into a game.
package packs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"collab/internal/join"
)

// ErrOff means the studio server has no third-party pack catalog (or
// predates it).
var ErrOff = errors.New("the studio server has no third-party asset packs; ask whoever runs it")

// File is one file of a pack, named relative to the pack folder.
type File struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// Pack is one third-party asset pack. List fills FileCount, Bytes and Thumb;
// Get fills Files.
type Pack struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Kind        string    `json:"kind"`
	Author      string    `json:"author"`
	License     string    `json:"license"`
	Source      string    `json:"source"`
	Description string    `json:"description,omitempty"`
	Tags        []string  `json:"tags,omitempty"`
	Added       time.Time `json:"added,omitempty"`
	Files       []File    `json:"files,omitempty"`
	FileCount   int       `json:"file_count,omitempty"`
	Bytes       int64     `json:"bytes,omitempty"`
	Thumb       []byte    `json:"thumb,omitempty"`
}

// Index is the catalog as the server hands it out. Unchanged is set when
// the server still has the version the app already cached, and Packs is
// then empty.
type Index struct {
	Version   string `json:"version"`
	Unchanged bool   `json:"unchanged,omitempty"`
	Packs     []Pack `json:"packs"`
}

// Folders are the game folders a pack kind lands in by default.
var Folders = map[string]string{
	"tiles":   "assets/art/tiles",
	"sprites": "assets/art/characters",
	"ui":      "assets/art/ui",
	"sfx":     "assets/audio/sfx",
	"music":   "assets/audio/music",
}

// Folder is where a pack of kind goes when the member doesn't pick a folder.
func Folder(kind string) string {
	if f, ok := Folders[kind]; ok {
		return f
	}
	return "assets/art"
}

// Client talks to collab-server's /api/packs routes.
type Client struct {
	Server string
	Token  string // the member's forge token
	HTTP   *http.Client
}

// NewClient checks the server URL and builds a client.
func NewClient(server, token string) (*Client, error) {
	u, err := url.Parse(server)
	if err != nil {
		return nil, fmt.Errorf("invalid server URL %q: %v", server, err)
	}
	if err := join.CheckSecure(u, "server URL"); err != nil {
		return nil, err
	}
	if token == "" {
		return nil, fmt.Errorf("not signed in: open collab and join the studio first")
	}
	return &Client{
		Server: strings.TrimRight(server, "/"),
		Token:  token,
		HTTP:   &http.Client{Timeout: 3 * time.Minute},
	}, nil
}

// List returns the catalog. When since is a version the server still has,
// it answers Unchanged and leaves Packs empty, so the app can keep its
// cached copy.
func (c *Client) List(ctx context.Context, since string) (Index, error) {
	path := "/api/packs"
	if since != "" {
		path += "?" + url.Values{"since": {since}}.Encode()
	}
	var out Index
	err := c.do(ctx, path, &out)
	if out.Packs == nil {
		out.Packs = []Pack{}
	}
	return out, err
}

// Get returns one pack with its file list.
func (c *Client) Get(ctx context.Context, id string) (Pack, error) {
	var out Pack
	return out, c.do(ctx, "/api/packs/"+url.PathEscape(id), &out)
}

// Download opens one file of a pack. The caller closes it.
func (c *Client) Download(ctx context.Context, id, name string) (io.ReadCloser, error) {
	segs := strings.Split(name, "/")
	for i := range segs {
		segs[i] = url.PathEscape(segs[i])
	}
	path := "/api/packs/" + url.PathEscape(id) + "/files/" + strings.Join(segs, "/")
	resp, err := c.get(ctx, path)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

func (c *Client) do(ctx context.Context, path string, out any) error {
	resp, err := c.get(ctx, path)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(resp.Body).Decode(out)
}

func (c *Client) get(ctx context.Context, path string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Server+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "token "+c.Token)
	req.Header.Set("Accept", "application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach the studio server: %v", err)
	}
	if resp.StatusCode < 300 {
		return resp, nil
	}
	defer resp.Body.Close()

	var e struct {
		Error string `json:"error"`
	}
	jsonErr := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&e)
	switch resp.StatusCode {
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		// A plain 404 is a server without these routes; a JSON one is a
		// pack or file that isn't there.
		if jsonErr != nil || e.Error == "" {
			return nil, ErrOff
		}
	case http.StatusUnauthorized:
		return nil, fmt.Errorf("the studio server didn't accept your sign-in; reopen collab so it can refresh it")
	}
	if e.Error == "" {
		e.Error = resp.Status
	}
	return nil, fmt.Errorf("%s", e.Error)
}
