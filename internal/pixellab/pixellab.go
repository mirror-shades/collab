// Package pixellab is a small client for the Pixel Lab v2 API
// (https://api.pixellab.ai/v2): pixel art images, characters, animations
// and tilesets. Only collab-server uses it: the studio's token never
// leaves the server.
package pixellab

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultBaseURL is the v2 API.
const DefaultBaseURL = "https://api.pixellab.ai/v2"

// Client calls the API with one bearer token.
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

// New builds a client for token.
func New(token string) *Client {
	return &Client{
		BaseURL: DefaultBaseURL,
		Token:   token,
		// sync generation (create-image-pixen, unzoom) can take a while
		HTTP: &http.Client{Timeout: 3 * time.Minute},
	}
}

// Error is a non-2xx answer from the API.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return fmt.Sprintf("pixel lab: %d %s", e.Status, e.Message) }

// StatusOf returns the HTTP status of an API error, or 0.
func StatusOf(err error) int {
	var e *Error
	if errors.As(err, &e) {
		return e.Status
	}
	return 0
}

// Image is the API's Base64Image.
type Image struct {
	Type   string `json:"type"`
	Base64 string `json:"base64"`
	Format string `json:"format,omitempty"`
}

// PNG wraps PNG bytes for a request.
func PNG(b []byte) *Image {
	return &Image{Type: "base64", Base64: base64.StdEncoding.EncodeToString(b), Format: "png"}
}

// Decode returns the image bytes, with or without a data: URI prefix.
func Decode(s string) ([]byte, error) {
	if strings.HasPrefix(s, "data:") {
		if i := strings.Index(s, ","); i >= 0 {
			s = s[i+1:]
		}
	}
	return base64.StdEncoding.DecodeString(strings.TrimSpace(s))
}

// Size is a width and height in pixels.
type Size struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Usage is what a call cost: in USD, or in subscription generations.
type Usage struct {
	Type        string   `json:"type,omitempty"`
	USD         *float64 `json:"usd,omitempty"`
	Generations *float64 `json:"generations,omitempty"`
}

// PixenRequest is POST /create-image-pixen: fast, synchronous.
type PixenRequest struct {
	Description  string `json:"description"`
	ImageSize    Size   `json:"image_size"`
	View         string `json:"view,omitempty"`
	NoBackground bool   `json:"no_background,omitempty"`
	Seed         *int   `json:"seed,omitempty"`
}

// ImageV2Request is POST /generate-image-v2: best quality, a background job.
type ImageV2Request struct {
	Description  string `json:"description"`
	ImageSize    Size   `json:"image_size"`
	NoBackground *bool  `json:"no_background,omitempty"`
	Seed         *int   `json:"seed,omitempty"`
}

// CharacterRequest is POST /create-character-v3.
type CharacterRequest struct {
	Description    string `json:"description"`
	Name           string `json:"name,omitempty"`
	ImageSize      *Size  `json:"image_size,omitempty"`
	NDirections    int    `json:"n_directions,omitempty"`
	View           string `json:"view,omitempty"`
	ReferenceImage *Image `json:"reference_image,omitempty"`
	Seed           *int   `json:"seed,omitempty"`
}

// AnimateRequest is POST /animate-with-text-v3.
type AnimateRequest struct {
	FirstFrame Image  `json:"first_frame"`
	Action     string `json:"action"`
	FrameCount int    `json:"frame_count,omitempty"`
	Seed       *int   `json:"seed,omitempty"`
}

// TilesetRequest is POST /create-tileset (top-down Wang tiles).
type TilesetRequest struct {
	LowerDescription      string `json:"lower_description"`
	UpperDescription      string `json:"upper_description"`
	TransitionDescription string `json:"transition_description,omitempty"`
	TileSize              *Size  `json:"tile_size,omitempty"`
	View                  string `json:"view,omitempty"`
	Seed                  *int   `json:"seed,omitempty"`
}

// UnzoomRequest is POST /unzoom: shrink upscaled pixel art to 1:1.
type UnzoomRequest struct {
	Image    Image `json:"image"`
	Quantize int   `json:"quantize,omitempty"`
}

// EditImage is one picture to edit, with its size.
type EditImage struct {
	Image  Image `json:"image"`
	Width  int   `json:"width"`
	Height int   `json:"height"`
}

// EditImagesRequest is POST /edit-images-v2: one text change applied to
// up to 16 pictures in one go, so a character's views or an animation's
// frames stay alike. Sides from 32 px.
type EditImagesRequest struct {
	Method       string      `json:"method"` // edit_with_text
	EditImages   []EditImage `json:"edit_images"`
	ImageSize    Size        `json:"image_size"`
	Description  string      `json:"description"`
	NoBackground *bool       `json:"no_background,omitempty"`
	Seed         *int        `json:"seed,omitempty"`
}

// EditPixenRequest is POST /edit-image-pixen: one small picture (sides
// a multiple of 4, at most 256), 1 generation.
type EditPixenRequest struct {
	Image        Image  `json:"image"`
	Description  string `json:"description"`
	NoBackground *bool  `json:"no_background,omitempty"`
	Seed         *int   `json:"seed,omitempty"`
}

// MaxEditImages is how many pictures one edit-images-v2 job takes at a
// given size (the larger side).
func MaxEditImages(side int) int {
	switch {
	case side <= 64:
		return 16
	case side <= 80:
		return 9
	case side <= 128:
		return 4
	}
	return 1
}

// Started is the answer of every endpoint that runs as a background job.
type Started struct {
	JobID       string `json:"background_job_id"`
	CharacterID string `json:"character_id,omitempty"`
	TilesetID   string `json:"tileset_id,omitempty"`
	Usage       *Usage `json:"usage,omitempty"`
}

// ImageResult is the answer of a synchronous image endpoint.
type ImageResult struct {
	Image Image  `json:"image"`
	Usage *Usage `json:"usage,omitempty"`
}

// Job is GET /background-jobs/{id}.
type Job struct {
	ID           string          `json:"id"`
	Status       string          `json:"status"` // processing, completed, failed (others while queued)
	Usage        *Usage          `json:"usage,omitempty"`
	LastResponse json.RawMessage `json:"last_response,omitempty"`
}

// Done reports whether the job has finished, either way.
func (j *Job) Done() bool { return j.Status == "completed" || j.Status == "failed" }

// FailureDetail is the job's error text, when it has one.
func (j *Job) FailureDetail() string {
	var r struct {
		Detail any `json:"detail"`
	}
	if json.Unmarshal(j.LastResponse, &r) != nil || r.Detail == nil {
		return ""
	}
	return detailText(r.Detail)
}

// CreateImagePixen makes one image and waits for it.
func (c *Client) CreateImagePixen(ctx context.Context, req PixenRequest) (*ImageResult, error) {
	var out ImageResult
	return &out, c.do(ctx, http.MethodPost, "/create-image-pixen", req, &out)
}

// GenerateImageV2 starts a best-quality image job.
func (c *Client) GenerateImageV2(ctx context.Context, req ImageV2Request) (*Started, error) {
	var out Started
	return &out, c.do(ctx, http.MethodPost, "/generate-image-v2", req, &out)
}

// CreateCharacter starts a character with 4 or 8 directional views.
func (c *Client) CreateCharacter(ctx context.Context, req CharacterRequest) (*Started, error) {
	var out Started
	return &out, c.do(ctx, http.MethodPost, "/create-character-v3", req, &out)
}

// Animate starts an animation from a first frame and a described motion.
func (c *Client) Animate(ctx context.Context, req AnimateRequest) (*Started, error) {
	var out Started
	return &out, c.do(ctx, http.MethodPost, "/animate-with-text-v3", req, &out)
}

// CreateTileset starts a top-down tileset.
func (c *Client) CreateTileset(ctx context.Context, req TilesetRequest) (*Started, error) {
	var out Started
	return &out, c.do(ctx, http.MethodPost, "/create-tileset", req, &out)
}

// EditImages starts a text edit of up to 16 pictures.
func (c *Client) EditImages(ctx context.Context, req EditImagesRequest) (*Started, error) {
	if req.Method == "" {
		req.Method = "edit_with_text"
	}
	var out Started
	return &out, c.do(ctx, http.MethodPost, "/edit-images-v2", req, &out)
}

// EditPixen starts a text edit of one small picture.
func (c *Client) EditPixen(ctx context.Context, req EditPixenRequest) (*Started, error) {
	var out Started
	return &out, c.do(ctx, http.MethodPost, "/edit-image-pixen", req, &out)
}

// Unzoom shrinks upscaled pixel art back to one pixel per pixel.
func (c *Client) Unzoom(ctx context.Context, req UnzoomRequest) (*ImageResult, error) {
	var out ImageResult
	return &out, c.do(ctx, http.MethodPost, "/unzoom", req, &out)
}

// Job reads a background job.
func (c *Client) Job(ctx context.Context, id string) (*Job, error) {
	var out Job
	return &out, c.do(ctx, http.MethodGet, "/background-jobs/"+url.PathEscape(id), nil, &out)
}

// CancelJob stops a job that is still processing.
func (c *Client) CancelJob(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/background-jobs/"+url.PathEscape(id), nil, nil)
}

// Character reads a stored character (its rotation_urls once completed).
func (c *Client) Character(ctx context.Context, id string) (json.RawMessage, error) {
	var out json.RawMessage
	return out, c.do(ctx, http.MethodGet, "/characters/"+url.PathEscape(id), nil, &out)
}

// Tileset reads a stored tileset. The API answers 423 while it is still
// being made.
func (c *Client) Tileset(ctx context.Context, id string) (json.RawMessage, error) {
	var out json.RawMessage
	return out, c.do(ctx, http.MethodGet, "/tilesets/"+url.PathEscape(id), nil, &out)
}

// Balance is GET /balance, kept raw: only the server admin reads it.
func (c *Client) Balance(ctx context.Context) (json.RawMessage, error) {
	var out json.RawMessage
	return out, c.do(ctx, http.MethodGet, "/balance", nil, &out)
}

// Download fetches a result file the API links to (character rotations).
func (c *Client) Download(ctx context.Context, rawURL string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" && !strings.HasPrefix(rawURL, c.BaseURL) {
		return nil, fmt.Errorf("pixel lab: refusing to download %q", rawURL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &Error{Status: resp.StatusCode, Message: "download failed"}
	}
	return io.ReadAll(io.LimitReader(resp.Body, 16<<20))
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
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
		return &Error{Status: resp.StatusCode, Message: errorMessage(b, resp.Status)}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 256<<20)).Decode(out)
}

// errorMessage pulls the readable part out of an error body: FastAPI's
// {"detail": "..."} or {"detail": [{"loc": [...], "msg": "..."}]}.
func errorMessage(b []byte, fallback string) string {
	var e struct {
		Detail any `json:"detail"`
	}
	if json.Unmarshal(b, &e) == nil && e.Detail != nil {
		if s := detailText(e.Detail); s != "" {
			return s
		}
	}
	if s := strings.TrimSpace(string(b)); s != "" && len(s) < 300 {
		return s
	}
	return fallback
}

func detailText(d any) string {
	switch v := d.(type) {
	case string:
		return v
	case []any:
		var parts []string
		for _, item := range v {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			msg, _ := m["msg"].(string)
			var loc []string
			if l, ok := m["loc"].([]any); ok {
				for _, p := range l {
					if p == "body" {
						continue
					}
					loc = append(loc, fmt.Sprint(p))
				}
			}
			if len(loc) > 0 {
				msg = strings.Join(loc, ".") + ": " + msg
			}
			if msg != "" {
				parts = append(parts, msg)
			}
		}
		return strings.Join(parts, "; ")
	case map[string]any:
		if s, ok := v["msg"].(string); ok {
			return s
		}
		if s, ok := v["message"].(string); ok {
			return s
		}
	}
	return ""
}
