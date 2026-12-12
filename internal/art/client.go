// Package art is the app's side of art generation: it asks collab-server
// (which holds the studio's Pixel Lab key) for pixel art, waits for it,
// and saves it into the game.
package art

import (
	"bytes"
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

// ErrOff means the server has no art generation: no Pixel Lab token, or
// a server from before it.
var ErrOff = errors.New("art generation isn't set up on the studio server; ask whoever runs it")

// ErrNoCredits means the studio's Pixel Lab account is empty.
var ErrNoCredits error = creditsError("the studio is out of Pixel Lab credits; ask whoever runs the server")

// NoCredits reports either account being empty.
func NoCredits(err error) bool { return errors.Is(err, errCredits) }

// errNoFalCredits is ErrNoCredits for sound.
var errNoFalCredits error = creditsError("the studio is out of fal.ai credits; ask whoever runs the server")

// ErrNoLibrary means the studio server has no shared asset library (an
// older server).
var ErrNoLibrary = errors.New("the studio server has no shared asset library yet; ask whoever runs it")

var errCredits = errors.New("out of credits")

type creditsError string

func (e creditsError) Error() string { return string(e) }
func (e creditsError) Unwrap() error { return errCredits }

// Image is one generated file.
type Image struct {
	Name string `json:"name"`
	PNG  []byte `json:"png"`           // the file: a PNG unless Ext says otherwise
	Ext  string `json:"ext,omitempty"` // wav, mp3, ...
}

// Result is the server's answer to a request or a poll.
type Result struct {
	Job    string          `json:"job,omitempty"`
	Status string          `json:"status"` // processing, completed, failed, cancelled
	Images []Image         `json:"images,omitempty"`
	Data   json.RawMessage `json:"data,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// Client talks to collab-server's /api/assets routes.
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
		// a quick image is made while the request waits
		HTTP: &http.Client{Timeout: 4 * time.Minute},
	}, nil
}

// Enabled asks whether the server can generate art.
func (c *Client) Enabled(ctx context.Context) (bool, error) {
	var out struct {
		Enabled bool `json:"enabled"`
	}
	err := c.do(ctx, http.MethodGet, "/api/assets/status", nil, &out)
	if errors.Is(err, ErrOff) {
		return false, nil
	}
	return out.Enabled, err
}

// Features says what the studio server can make: art (Pixel Lab) and
// sound (fal.ai: sound effects, music, voices).
func (c *Client) Features(ctx context.Context) (art, sound bool, err error) {
	var out struct {
		Enabled bool `json:"enabled"`
		Sound   bool `json:"sound"`
	}
	err = c.do(ctx, http.MethodGet, "/api/assets/status", nil, &out)
	if errors.Is(err, ErrOff) {
		return false, false, nil
	}
	return out.Enabled, out.Sound, err
}

// Start asks for kind (image, character, animate, tileset, unzoom). A
// quick image comes back completed; everything else comes back processing.
func (c *Client) Start(ctx context.Context, kind string, req any) (*Result, error) {
	var out Result
	return &out, c.do(ctx, http.MethodPost, "/api/assets/"+kind, req, &out)
}

// Poll reads a job.
func (c *Client) Poll(ctx context.Context, job string) (*Result, error) {
	var out Result
	return &out, c.do(ctx, http.MethodGet, "/api/assets/jobs/"+url.PathEscape(job), nil, &out)
}

// Cancel stops a job.
func (c *Client) Cancel(ctx context.Context, job string) error {
	return c.do(ctx, http.MethodDelete, "/api/assets/jobs/"+url.PathEscape(job), nil, nil)
}

// Charge is one generation the member asked for and what it cost: USD,
// subscription generations, or both (Pixel Lab bills either way).
type Charge struct {
	Time        time.Time `json:"time"`
	Kind        string    `json:"kind"`
	Game        string    `json:"game,omitempty"`
	Description string    `json:"description,omitempty"`
	Status      string    `json:"status"`
	USD         *float64  `json:"usd,omitempty"`
	Generations *float64  `json:"generations,omitempty"`
}

// Mine lists the member's own generations, oldest first. ErrOff means the
// server keeps no record for members (no generation, or an older server).
func (c *Client) Mine(ctx context.Context) ([]Charge, error) {
	var out struct {
		Charges []Charge `json:"charges"`
	}
	err := c.do(ctx, http.MethodGet, "/api/assets/mine", nil, &out)
	return out.Charges, err
}

// Wait polls res's job until it ends, calling progress now and then. A
// result that is already finished comes straight back. When ctx ends the
// job is cancelled, so it stops costing.
func (c *Client) Wait(ctx context.Context, res *Result, every time.Duration, progress func(elapsed time.Duration)) (*Result, error) {
	start := time.Now()
	lastSaid := start
	busy := 0
	for res.Status == "processing" {
		select {
		case <-ctx.Done():
			stop, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			_ = c.Cancel(stop, res.Job)
			cancel()
			return nil, fmt.Errorf("stopped; the job was cancelled")
		case <-time.After(every):
		}
		next, err := c.Poll(ctx, res.Job)
		if err != nil {
			if ctx.Err() != nil {
				continue // the select above cancels it
			}
			// the server or Pixel Lab hiccuped: keep waiting a while
			if busy++; busy <= 5 {
				continue
			}
			return nil, err
		}
		busy = 0
		next.Job = res.Job
		res = next
		if progress != nil && time.Since(lastSaid) >= 10*time.Second {
			lastSaid = time.Now()
			progress(time.Since(start))
		}
	}
	switch res.Status {
	case "completed":
		if len(res.Images) == 0 {
			return nil, fmt.Errorf("Pixel Lab finished but sent no images")
		}
		return res, nil
	case "failed":
		msg := res.Error
		if msg == "" {
			msg = "Pixel Lab could not make it"
		}
		return nil, fmt.Errorf("%s", msg)
	}
	return nil, fmt.Errorf("the job ended as %q", res.Status)
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Server+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "token "+c.Token)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("could not reach the studio server: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&e)
		switch resp.StatusCode {
		case http.StatusNotFound, http.StatusMethodNotAllowed:
			switch {
			case strings.HasPrefix(path, "/api/library"):
				if e.Error == "" {
					// no such route: the server predates the library
					return ErrNoLibrary
				}
				// a missing entry: the server's own words
			case e.Error == "" || strings.HasPrefix(path, "/api/assets/status") ||
				!strings.HasPrefix(path, "/api/assets/jobs/"):
				// no such route: art is off, or the server predates it
				return ErrOff
			}
		case http.StatusPaymentRequired:
			if strings.Contains(e.Error, "fal.ai") {
				return errNoFalCredits
			}
			return ErrNoCredits
		case http.StatusUnauthorized:
			return fmt.Errorf("the studio server didn't accept your sign-in; reopen collab so it can refresh it")
		}
		if e.Error == "" {
			e.Error = resp.Status
		}
		return fmt.Errorf("%s", e.Error)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
