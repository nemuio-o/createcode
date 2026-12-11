package browser

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func writePNG(t *testing.T, path string, w, h int, fill color.RGBA) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, fill)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCompareIdentical(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.png")
	writePNG(t, a, 4, 3, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	// A second copy at the same content.
	b := filepath.Join(dir, "b.png")
	writePNG(t, b, 4, 3, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	res, diff, err := Compare(a, b, 0)
	if err != nil {
		t.Fatal(err)
	}
	if res.Differing != 0 || res.Ratio != 0 || res.Total != 12 || res.Width != 4 || res.Height != 3 {
		t.Fatalf("result = %+v, want no differences", res)
	}
	if _, err := png.Decode(bytes.NewReader(diff)); err != nil {
		t.Fatalf("diff is not a PNG: %v", err)
	}
}

func TestCompareDifferenceAndTolerance(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.png")
	writePNG(t, a, 2, 2, color.RGBA{A: 255})
	b := filepath.Join(dir, "b.png")
	writePNG(t, b, 2, 2, color.RGBA{R: 255, A: 255})
	res, _, err := Compare(a, b, 0)
	if err != nil {
		t.Fatal(err)
	}
	if res.Differing != 4 {
		t.Fatalf("differing = %d, want 4", res.Differing)
	}
	if res.Ratio != 1 {
		t.Fatalf("ratio = %v, want 1", res.Ratio)
	}
	// A tolerance of 255 makes every channel difference insignificant.
	res, _, err = Compare(a, b, 255)
	if err != nil {
		t.Fatal(err)
	}
	if res.Differing != 0 {
		t.Fatalf("tolerance 255: differing = %d, want 0", res.Differing)
	}
}

func TestCompareSizeMismatch(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.png")
	writePNG(t, a, 2, 2, color.RGBA{A: 255})
	b := filepath.Join(dir, "b.png")
	writePNG(t, b, 3, 2, color.RGBA{A: 255})
	if _, _, err := Compare(a, b, 0); err == nil {
		t.Fatalf("size mismatch: err = nil, want error")
	}
	if _, _, err := Compare(filepath.Join(dir, "missing.png"), a, 0); err == nil {
		t.Fatalf("missing file: err = nil, want error")
	}
}
