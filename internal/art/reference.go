package art

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/jpeg" // reference art may be a JPEG
	"image/png"
	"strings"
)

// MaxReferenceSide is the biggest starting art Pixel Lab takes. Bigger is
// usually upscaled pixel art, which Unzoom shrinks back first.
const MaxReferenceSide = 256

// Reference readies art to start from (a character's look, an animation's
// first frame): PNG, at most MaxReferenceSide a side. shrunk says whether
// it had to be unzoomed on the way.
func (c *Client) Reference(ctx context.Context, b []byte, game string) (out []byte, shrunk bool, err error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, false, fmt.Errorf("not a PNG or JPEG: %v", err)
	}
	if cfg.Width <= MaxReferenceSide && cfg.Height <= MaxReferenceSide {
		if format == "png" {
			return b, false, nil
		}
		img, _, err := image.Decode(bytes.NewReader(b))
		if err != nil {
			return nil, false, err
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return nil, false, err
		}
		return buf.Bytes(), false, nil
	}
	if out, err = c.Unzoom(ctx, b, game); err != nil {
		return nil, false, err
	}
	if cfg, _, err = image.DecodeConfig(bytes.NewReader(out)); err == nil &&
		(cfg.Width > MaxReferenceSide || cfg.Height > MaxReferenceSide) {
		return nil, true, fmt.Errorf("it is still %dx%d after shrinking; use art at most %d pixels a side",
			cfg.Width, cfg.Height, MaxReferenceSide)
	}
	return out, true, nil
}

// Unzoom shrinks upscaled pixel art to one pixel per pixel.
func (c *Client) Unzoom(ctx context.Context, b []byte, game string) ([]byte, error) {
	res, err := c.Start(ctx, "unzoom", map[string]any{"game": game, "image": b})
	if err != nil {
		return nil, err
	}
	if len(res.Images) != 1 {
		return nil, fmt.Errorf("unzoom sent %d images, want 1", len(res.Images))
	}
	return res.Images[0].PNG, nil
}

// View turns low-top-down into Pixel Lab's "low top-down"; side stays side.
func View(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	switch v {
	case "low-top-down", "high-top-down":
		return strings.Replace(v, "-", " ", 1)
	}
	return v
}
