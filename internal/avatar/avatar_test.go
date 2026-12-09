package avatar

import (
	"bytes"
	"image/png"
	"testing"
)

func TestPNG(t *testing.T) {
	a, err := PNG([]byte("logan"))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(a))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != Size || b.Dy() != Size {
		t.Fatalf("size = %v", b)
	}

	// mirrored: column 0 matches column 4, row by row
	for y := 0; y < cells; y++ {
		cy := margin + y*cell + cell/2
		l := img.At(margin+cell/2, cy)
		r := img.At(margin+4*cell+cell/2, cy)
		if l != r {
			t.Fatalf("row %d not mirrored", y)
		}
	}

	same, _ := PNG([]byte("logan"))
	if !bytes.Equal(a, same) {
		t.Fatal("same seed should draw the same picture")
	}
	other, _ := PNG([]byte("logan-2"))
	if bytes.Equal(a, other) {
		t.Fatal("different seeds should draw different pictures")
	}
}

func TestNewIsRandom(t *testing.T) {
	a, _ := New()
	b, _ := New()
	if bytes.Equal(a, b) {
		t.Fatal("two new avatars should differ")
	}
}
