package art

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// LibraryFile is one file of a shared library entry; Data is the file,
// base64 in JSON, and is left out of list answers.
type LibraryFile struct {
	Name string `json:"name"`
	Ext  string `json:"ext,omitempty"`
	Data []byte `json:"data,omitempty"`
}

// LibraryItem is one asset of the studio's shared library.
type LibraryItem struct {
	ID          string         `json:"id"`
	Kind        string         `json:"kind"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Settings    map[string]any `json:"settings,omitempty"`
	By          string         `json:"by,omitempty"`
	Member      string         `json:"member,omitempty"`
	Game        string         `json:"game,omitempty"`
	Created     time.Time      `json:"created"`
	Files       []LibraryFile  `json:"files"`
	Thumb       []byte         `json:"thumb,omitempty"` // a small preview picture, in lists
}

// Library searches the studio's shared assets: q narrows by words, kind by
// asset kind (both optional). Best matches come first, newest first when q
// is empty.
func (c *Client) Library(ctx context.Context, q, kind string) ([]LibraryItem, error) {
	v := url.Values{}
	if q != "" {
		v.Set("q", q)
	}
	if kind != "" {
		v.Set("kind", kind)
	}
	path := "/api/library"
	if e := v.Encode(); e != "" {
		path += "?" + e
	}
	var out struct {
		Items []LibraryItem `json:"items"`
	}
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	if out.Items == nil {
		out.Items = []LibraryItem{}
	}
	return out.Items, err
}

// LibraryGet reads one shared asset with its files.
func (c *Client) LibraryGet(ctx context.Context, id string) (LibraryItem, error) {
	var out LibraryItem
	err := c.do(ctx, http.MethodGet, "/api/library/"+url.PathEscape(id), nil, &out)
	return out, err
}

// LibraryPublish shares an asset; its files carry their data.
func (c *Client) LibraryPublish(ctx context.Context, item LibraryItem) (LibraryItem, error) {
	var out LibraryItem
	err := c.do(ctx, http.MethodPost, "/api/library", item, &out)
	return out, err
}

// LibraryRemove takes a shared asset out of the library.
func (c *Client) LibraryRemove(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/library/"+url.PathEscape(id), nil, nil)
}
