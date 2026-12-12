// Package library is the app's side of the studio's free asset library:
// it lists the packs kept on collab-server and downloads their files into
// the game.
package library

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

// ErrOff means the studio server has no asset library (or predates it).
var ErrOff = errors.New("the studio server has no asset library; ask whoever runs it")

// File is one file of a pack, named relative to the pack folder.
type File struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// Pack is one free asset pack. List fills FileCount and Bytes; Get fills
// Files.
type Pack struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Author      string   `json:"author,omitempty"`
	License     string   `json:"license,omitempty"`
	Source      string   `json:"source,omitempty"`
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Files       []File   `json:"files,omitempty"`
	FileCount   int      `json:"file_count,omitempty"`
	Bytes       int64    `json:"bytes,omitempty"`
}

// Client talks to collab-server's /api/library routes.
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
		HTTP:   &http.Client{Timeout: 2 * time.Minute},
	}, nil
}

// List returns the packs, narrowed by q and tag when they are set.
func (c *Client) List(ctx context.Context, q, tag string) ([]Pack, error) {
	v := url.Values{}
	if q != "" {
		v.Set("q", q)
	}
	if tag != "" {
		v.Set("tag", tag)
	}
	path := "/api/library"
	if e := v.Encode(); e != "" {
		path += "?" + e
	}
	var out struct {
		Packs []Pack `json:"packs"`
	}
	err := c.do(ctx, path, &out)
	return out.Packs, err
}

// Get returns one pack with its file list.
func (c *Client) Get(ctx context.Context, id string) (Pack, error) {
	var p Pack
	return p, c.do(ctx, "/api/library/"+url.PathEscape(id), &p)
}

// Download reads one file of a pack.
func (c *Client) Download(ctx context.Context, id, name string) ([]byte, error) {
	segs := strings.Split(name, "/")
	for i := range segs {
		segs[i] = url.PathEscape(segs[i])
	}
	path := "/api/library/" + url.PathEscape(id) + "/files/" + strings.Join(segs, "/")
	resp, err := c.get(ctx, path)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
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
	case http.StatusNotFound:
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
