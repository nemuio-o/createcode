package attach

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"strconv"
	"strings"
)

const DefaultMaxImageDim = 1568

const maxImageDimEnv = "CREATECODE_IMAGE_MAX_DIM"

const jpegQuality = 85

func maxImageDim() int {
	raw := strings.TrimSpace(os.Getenv(maxImageDimEnv))
	if raw == "" {
		return DefaultMaxImageDim
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return DefaultMaxImageDim
	}
	if n < 0 {
		return 0
	}
	return n
}

func Resize(data []byte, mediaType string) []byte {
	limit := maxImageDim()
	if limit <= 0 || len(data) == 0 {
		return data
	}
	var format string
	switch strings.ToLower(strings.TrimSpace(mediaType)) {
	case "image/png":
		format = "png"
	case "image/jpeg":
		format = "jpeg"
	default:
		return data
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return data
	}
	w, h := cfg.Width, cfg.Height
	long := w
	if h > long {
		long = h
	}
	if long <= limit || w <= 0 || h <= 0 {
		return data
	}
	dw := w * limit / long
	dh := h * limit / long
	if dw < 1 {
		dw = 1
	}
	if dh < 1 {
		dh = 1
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return data
	}
	dst := scaleBox(src, dw, dh)
	var buf bytes.Buffer
	if format == "png" {
		err = png.Encode(&buf, dst)
	} else {
		err = jpeg.Encode(&buf, dst, &jpeg.Options{Quality: jpegQuality})
	}
	if err != nil {
		return data
	}
	if buf.Len() >= len(data) {
		return data
	}
	return buf.Bytes()
}

func scaleBox(src image.Image, dw, dh int) *image.NRGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		y0 := b.Min.Y + y*sh/dh
		y1 := b.Min.Y + (y+1)*sh/dh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < dw; x++ {
			x0 := b.Min.X + x*sw/dw
			x1 := b.Min.X + (x+1)*sw/dw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var sr, sg, sb, sa uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					r, g, bl, a := src.At(sx, sy).RGBA()
					sr += uint64(r)
					sg += uint64(g)
					sb += uint64(bl)
					sa += uint64(a)
				}
			}
			n := uint64((x1 - x0) * (y1 - y0))
			if sa == 0 {
				continue
			}

			avgA := sa / n
			if avgA == 0 {
				continue
			}
			dst.SetNRGBA(x, y, color.NRGBA{
				R: uint8(sr / n * 0xffff / avgA >> 8),
				G: uint8(sg / n * 0xffff / avgA >> 8),
				B: uint8(sb / n * 0xffff / avgA >> 8),
				A: uint8(avgA >> 8),
			})
		}
	}
	return dst
}
