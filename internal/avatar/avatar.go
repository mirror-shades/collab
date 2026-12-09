// Package avatar draws identicons: a mirrored 5x5 grid of squares in one
// colour on a light background, picked from a seed. Every account gets one
// when it is made; a new account gets a new one, even with the same name.
package avatar

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"image"
	"image/color"
	"image/png"
	"math"
)

const (
	cells  = 5
	cell   = 70                    // pixels per square
	margin = cell / 2              // border around the grid
	Size   = cells*cell + 2*margin // 420x420, what forges expect
)

// New draws an identicon from a fresh random seed.
func New() ([]byte, error) {
	seed := make([]byte, 16)
	if _, err := rand.Read(seed); err != nil {
		return nil, err
	}
	return PNG(seed)
}

// PNG draws the identicon for seed. The same seed always gives the same
// picture.
func PNG(seed []byte) ([]byte, error) {
	sum := sha256.Sum256(seed)

	// colour: hue from the hash, saturation and lightness in a range that
	// reads well on the light background
	hue := float64(uint16(sum[0])<<8|uint16(sum[1])) / 65536 * 360
	sat := 0.45 + float64(sum[2])/255*0.2
	light := 0.45 + float64(sum[3])/255*0.15
	fg := hsl(hue, sat, light)
	bg := color.RGBA{0xf0, 0xf0, 0xf0, 0xff}

	// which squares are filled: the left three columns from the hash, the
	// right two mirror them
	var on [cells][cells]bool
	filled := 0
	bit := 0
	for y := 0; y < cells; y++ {
		for x := 0; x < (cells+1)/2; x++ {
			b := sum[4+bit/8]>>(bit%8)&1 == 1
			bit++
			on[y][x], on[y][cells-1-x] = b, b
			if b {
				filled++
			}
		}
	}
	if filled == 0 {
		on[cells/2][cells/2] = true // never a blank square
	}

	img := image.NewRGBA(image.Rect(0, 0, Size, Size))
	for py := 0; py < Size; py++ {
		for px := 0; px < Size; px++ {
			c := bg
			x, y := (px-margin)/cell, (py-margin)/cell
			if px >= margin && py >= margin && x < cells && y < cells && on[y][x] {
				c = fg
			}
			img.SetRGBA(px, py, c)
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// hsl turns hue (0-360), saturation and lightness (0-1) into a colour.
func hsl(h, s, l float64) color.RGBA {
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := l - c/2
	var r, g, b float64
	switch {
	case h < 60:
		r, g, b = c, x, 0
	case h < 120:
		r, g, b = x, c, 0
	case h < 180:
		r, g, b = 0, c, x
	case h < 240:
		r, g, b = 0, x, c
	case h < 300:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	to := func(v float64) uint8 { return uint8(math.Round((v + m) * 255)) }
	return color.RGBA{to(r), to(g), to(b), 0xff}
}
