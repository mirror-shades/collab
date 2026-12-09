// Package fal talks to fal.ai's queue API: sound effects, music and
// voices for games. Every model is a job: submit, ask how it is going,
// then fetch the result, whose files are download links on fal's CDN.
package fal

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
)

// DefaultBaseURL is the queue API.
const DefaultBaseURL = "https://queue.fal.run"

// The models collab uses, and what fal charges for them (from each
// model's page; fal does not report the cost of a request).
const (
	ModelSound = "sonilo/v1.1/text-to-sound-effects" // $0.0018 per second
	ModelMusic = "fal-ai/ace-step/prompt-to-audio"   // $0.0002 per second
	ModelVoice = "fal-ai/kokoro/american-english"    // $0.02 per 1000 characters
)

// Voices are Kokoro's American English voices: af_ women, am_ men.
var Voices = []string{
	"af_heart", "af_alloy", "af_aoede", "af_bella", "af_jessica", "af_kore", "af_nicole", "af_nova",
	"af_river", "af_sarah", "af_sky", "am_adam", "am_echo", "am_eric", "am_fenrir", "am_liam",
	"am_michael", "am_onyx", "am_puck", "am_santa",
}

// Client calls fal.ai with the studio's key.
type Client struct {
	Key     string
	BaseURL string
	HTTP    *http.Client
}

// New returns a client for the real API.
func New(key string) *Client {
	return &Client{Key: key, BaseURL: DefaultBaseURL, HTTP: &http.Client{Timeout: 2 * time.Minute}}
}

// Error is fal refusing or failing a request.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return fmt.Sprintf("fal.ai %d: %s", e.Status, e.Message) }

// StatusOf is err's HTTP status, or 0.
func StatusOf(err error) int {
	var e *Error
	if errors.As(err, &e) {
		return e.Status
	}
	return 0
}

// Status is a request's progress.
type Status struct {
	Status string `json:"status"` // IN_QUEUE, IN_PROGRESS, COMPLETED
	Error  string `json:"error,omitempty"`
}

// Done reports whether the request has finished, well or not.
func (s *Status) Done() bool { return s.Status == "COMPLETED" }

// Submit queues a request and returns its id.
func (c *Client) Submit(ctx context.Context, model string, input any) (string, error) {
	var out struct {
		RequestID string `json:"request_id"`
	}
	if err := c.do(ctx, http.MethodPost, "/"+model, input, &out); err != nil {
		return "", err
	}
	if out.RequestID == "" {
		return "", &Error{Status: http.StatusBadGateway, Message: "no request id in the answer"}
	}
	return out.RequestID, nil
}

// Status asks how a request is going.
func (c *Client) Status(ctx context.Context, model, id string) (*Status, error) {
	var out Status
	return &out, c.do(ctx, http.MethodGet, requests(model, id)+"/status", nil, &out)
}

// Result fetches a finished request's answer.
func (c *Client) Result(ctx context.Context, model, id string) (json.RawMessage, error) {
	var out json.RawMessage
	return out, c.do(ctx, http.MethodGet, requests(model, id), nil, &out)
}

// Cancel stops a request still in the queue.
func (c *Client) Cancel(ctx context.Context, model, id string) error {
	return c.do(ctx, http.MethodPut, requests(model, id)+"/cancel", nil, nil)
}

// requests is a request's path: status and results live under the
// model's owner/app only, not its full path.
func requests(model, id string) string {
	parts := strings.SplitN(model, "/", 3)
	if len(parts) > 2 {
		parts = parts[:2]
	}
	return "/" + strings.Join(parts, "/") + "/requests/" + url.PathEscape(id)
}

// FileURL is the download link of the result's file under key (audio,
// image).
func FileURL(result json.RawMessage, key string) (string, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(result, &m); err != nil {
		return "", fmt.Errorf("unreadable result: %v", err)
	}
	var f struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(m[key], &f); err != nil || f.URL == "" {
		return "", fmt.Errorf("no %s in the result", key)
	}
	return f.URL, nil
}

// MaxDownload caps a downloaded file (a few minutes of WAV).
const MaxDownload = 64 << 20

// Download fetches a result file. Only https links are followed, except
// below BaseURL (tests).
func (c *Client) Download(ctx context.Context, link string) ([]byte, error) {
	if !strings.HasPrefix(link, "https://") && !strings.HasPrefix(link, c.base()+"/") {
		return nil, fmt.Errorf("refusing to download %q", link)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &Error{Status: resp.StatusCode, Message: "download failed"}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, MaxDownload+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxDownload {
		return nil, fmt.Errorf("the file is over %d MB", MaxDownload>>20)
	}
	return b, nil
}

func (c *Client) base() string {
	if c.BaseURL == "" {
		return DefaultBaseURL
	}
	return strings.TrimRight(c.BaseURL, "/")
}

func (c *Client) http() *http.Client {
	if c.HTTP == nil {
		return http.DefaultClient
	}
	return c.HTTP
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
	req, err := http.NewRequestWithContext(ctx, method, c.base()+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Key "+c.Key)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &Error{Status: resp.StatusCode, Message: errorMessage(b)}
	}
	if out == nil || len(bytes.TrimSpace(b)) == 0 {
		return nil
	}
	if raw, ok := out.(*json.RawMessage); ok {
		*raw = append(json.RawMessage(nil), b...)
		return nil
	}
	return json.Unmarshal(b, out)
}

// errorMessage reads fal's error bodies: {"detail": "text"} or
// {"detail": [{"msg": ..., "loc": [...]}]}.
func errorMessage(b []byte) string {
	var e struct {
		Detail json.RawMessage `json:"detail"`
		Error  string          `json:"error"`
	}
	if json.Unmarshal(b, &e) == nil {
		var s string
		if json.Unmarshal(e.Detail, &s) == nil && s != "" {
			return s
		}
		var list []struct {
			Msg string `json:"msg"`
			Loc []any  `json:"loc"`
		}
		if json.Unmarshal(e.Detail, &list) == nil && len(list) > 0 {
			var parts []string
			for _, d := range list {
				field := ""
				if len(d.Loc) > 0 {
					field = fmt.Sprint(d.Loc[len(d.Loc)-1]) + ": "
				}
				parts = append(parts, field+d.Msg)
			}
			return strings.Join(parts, "; ")
		}
		if e.Error != "" {
			return e.Error
		}
	}
	s := strings.TrimSpace(string(b))
	if len(s) > 200 {
		s = s[:200]
	}
	if s == "" {
		s = "no details"
	}
	return s
}
