package attach

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func makeTestImage(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(x * 255 / w),
				G: uint8(y * 255 / h),
				B: uint8((x + y) * 255 / (w + h)),
				A: 255,
			})
		}
	}
	return img
}

func encodeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, makeTestImage(w, h)); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func encodeTestJPEG(t *testing.T, w, h, quality int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, makeTestImage(w, h), &jpeg.Options{Quality: quality}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func decodeDims(t *testing.T, data []byte) (int, int, string) {
	t.Helper()
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Width, cfg.Height, format
}

func TestResizeKeepsImageWithinLimit(t *testing.T) {
	data := encodeTestPNG(t, 100, 80)
	got := Resize(data, "image/png")
	if !bytes.Equal(got, data) {
		t.Fatalf("small image was modified: %d -> %d bytes", len(data), len(got))
	}
}

func TestResizeDownscalesPNG(t *testing.T) {
	data := encodeTestPNG(t, 4000, 2000)
	got := Resize(data, "image/png")
	w, h, format := decodeDims(t, got)
	if format != "png" {
		t.Fatalf("format = %q, want png", format)
	}
	if w != DefaultMaxImageDim || h != DefaultMaxImageDim/2 {
		t.Fatalf("dims = %dx%d, want %dx%d", w, h, DefaultMaxImageDim, DefaultMaxImageDim/2)
	}
	if len(got) >= len(data) {
		t.Fatalf("resized image not smaller: %d -> %d", len(data), len(got))
	}
}

func TestResizeDownscalesJPEG(t *testing.T) {
	data := encodeTestJPEG(t, 3200, 1600, 95)
	got := Resize(data, "image/jpeg")
	w, h, format := decodeDims(t, got)
	if format != "jpeg" {
		t.Fatalf("format = %q, want jpeg", format)
	}
	if w != DefaultMaxImageDim || h != DefaultMaxImageDim/2 {
		t.Fatalf("dims = %dx%d, want %dx%d", w, h, DefaultMaxImageDim, DefaultMaxImageDim/2)
	}
}

func TestResizeKeepsAspectRatio(t *testing.T) {
	data := encodeTestPNG(t, 3000, 1000)
	got := Resize(data, "image/png")
	w, h, _ := decodeDims(t, got)
	if w != DefaultMaxImageDim {
		t.Fatalf("width = %d, want %d", w, DefaultMaxImageDim)
	}
	want := 1000 * DefaultMaxImageDim / 3000
	if h != want {
		t.Fatalf("height = %d, want %d", h, want)
	}
}

func TestResizeLeavesUnsupportedFormats(t *testing.T) {
	var gifBuf bytes.Buffer
	if err := gif.Encode(&gifBuf, makeTestImage(2000, 1000), nil); err != nil {
		t.Fatal(err)
	}
	gifData := gifBuf.Bytes()
	got := Resize(gifData, "image/gif")
	if !bytes.Equal(got, gifData) {
		t.Fatal("gif was modified")
	}
	webpData := []byte("RIFF0000WEBPVP8 ")
	got = Resize(webpData, "image/webp")
	if !bytes.Equal(got, webpData) {
		t.Fatal("webp was modified")
	}
}

func TestResizeDisabledByEnv(t *testing.T) {
	t.Setenv(maxImageDimEnv, "0")
	data := encodeTestPNG(t, 4000, 2000)
	got := Resize(data, "image/png")
	if !bytes.Equal(got, data) {
		t.Fatal("resize ran while disabled")
	}
}

func TestResizeEnvOverride(t *testing.T) {
	t.Setenv(maxImageDimEnv, "200")
	data := encodeTestPNG(t, 400, 200)
	got := Resize(data, "image/png")
	w, h, _ := decodeDims(t, got)
	if w != 200 || h != 100 {
		t.Fatalf("dims = %dx%d, want 200x100", w, h)
	}
}

func TestResizeInvalidEnvFallsBackToDefault(t *testing.T) {
	t.Setenv(maxImageDimEnv, "not-a-number")
	data := encodeTestPNG(t, 4000, 2000)
	got := Resize(data, "image/png")
	w, h, _ := decodeDims(t, got)
	if w != DefaultMaxImageDim || h != DefaultMaxImageDim/2 {
		t.Fatalf("dims = %dx%d, want %dx%d", w, h, DefaultMaxImageDim, DefaultMaxImageDim/2)
	}
}

func TestLoadImagesResizesLargeImage(t *testing.T) {
	root := t.TempDir()
	data := encodeTestPNG(t, 4000, 2000)
	if err := os.WriteFile(filepath.Join(root, "big.png"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	images, err := LoadImages(root, []string{"big.png"})
	if err != nil {
		t.Fatal(err)
	}
	if len(images) != 1 || images[0].MediaType != "image/png" {
		t.Fatalf("images = %+v", images)
	}
	w, h, _ := decodeDims(t, images[0].Data)
	if w != DefaultMaxImageDim || h != DefaultMaxImageDim/2 {
		t.Fatalf("dims = %dx%d, want %dx%d", w, h, DefaultMaxImageDim, DefaultMaxImageDim/2)
	}
}
