package browser

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
)

// CompareResult summarizes a pixel comparison of two same-sized images.
type CompareResult struct {
	Width, Height int
	Differing     int
	Total         int
	Ratio         float64
}

// Compare decodes two PNGs of equal size and reports how many pixels differ by
// more than tolerance (0-255 per channel). It also returns a PNG diff image
// where differing pixels are red over a dimmed copy of b.
func Compare(aPath, bPath string, tolerance uint8) (CompareResult, []byte, error) {
	a, err := loadPNG(aPath)
	if err != nil {
		return CompareResult{}, nil, err
	}
	b, err := loadPNG(bPath)
	if err != nil {
		return CompareResult{}, nil, err
	}
	ab, bb := a.Bounds(), b.Bounds()
	if ab.Dx() != bb.Dx() || ab.Dy() != bb.Dy() {
		return CompareResult{}, nil, fmt.Errorf("image size mismatch: %dx%d vs %dx%d", ab.Dx(), ab.Dy(), bb.Dx(), bb.Dy())
	}
	w, h := ab.Dx(), ab.Dy()
	diff := image.NewRGBA(image.Rect(0, 0, w, h))
	differing := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			ca := a.At(ab.Min.X+x, ab.Min.Y+y)
			cb := b.At(bb.Min.X+x, bb.Min.Y+y)
			if differs(ca, cb, tolerance) {
				differing++
				diff.Set(x, y, color.RGBA{R: 255, A: 255})
				continue
			}
			r, g, bl, _ := cb.RGBA()
			diff.Set(x, y, color.RGBA{R: uint8(r >> 9), G: uint8(g >> 9), B: uint8(bl >> 9), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, diff); err != nil {
		return CompareResult{}, nil, err
	}
	return CompareResult{
		Width: w, Height: h,
		Differing: differing, Total: w * h,
		Ratio: float64(differing) / float64(w*h),
	}, buf.Bytes(), nil
}

func loadPNG(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	return img, nil
}

func differs(a, b color.Color, tolerance uint8) bool {
	ar, ag, ab, aa := a.RGBA()
	br, bg, bb, ba := b.RGBA()
	t := uint32(tolerance) * 0x101
	return absDiff(ar, br) > t || absDiff(ag, bg) > t || absDiff(ab, bb) > t || absDiff(aa, ba) > t
}

func absDiff(x, y uint32) uint32 {
	if x > y {
		return x - y
	}
	return y - x
}
