package attach

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/nemuio-o/createcode/internal/provider"
)

// Image is one image attachment loaded from the workspace.
type Image struct {
	Path      string
	MediaType string
	Data      []byte
}

// ContentPart converts the image to a provider content part.
func (i Image) ContentPart() provider.ContentPart {
	return provider.Base64ImagePart(i.MediaType, base64.StdEncoding.EncodeToString(i.Data))
}

// LoadImages reads image files confined to root. Only png, jpeg, webp and gif
// are accepted, and each decoded file must be at most provider.MaxImageBytes.
// PNG/JPEG images larger than the long-edge cap are downscaled; see Resize.
func LoadImages(root string, paths []string) ([]Image, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	realRoot := absRoot
	if r, err := filepath.EvalSymlinks(absRoot); err == nil {
		realRoot = r
	}
	out := make([]Image, 0, len(paths))
	for _, p := range paths {
		if strings.TrimSpace(p) == "" {
			return nil, fmt.Errorf("empty image path")
		}
		abs := p
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(absRoot, p)
		}
		abs = filepath.Clean(abs)
		rel, rerr := filepath.Rel(absRoot, abs)
		if rerr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("image path %q escapes the workspace", p)
		}
		info, serr := os.Stat(abs)
		if serr != nil {
			return nil, fmt.Errorf("image %q: %w", p, serr)
		}
		if info.IsDir() {
			return nil, fmt.Errorf("image %q is a directory", p)
		}
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			if relReal, err := filepath.Rel(realRoot, real); err != nil || relReal == ".." || strings.HasPrefix(relReal, ".."+string(filepath.Separator)) {
				return nil, fmt.Errorf("image path %q escapes the workspace via a symlink", p)
			}
		}
		f, oerr := os.Open(abs)
		if oerr != nil {
			return nil, fmt.Errorf("image %q: %w", p, oerr)
		}
		data, rerr := io.ReadAll(io.LimitReader(f, provider.MaxImageBytes+1))
		f.Close()
		if rerr != nil {
			return nil, fmt.Errorf("image %q: %w", p, rerr)
		}
		image, err := FromBytes(p, data)
		if err != nil {
			return nil, err
		}
		out = append(out, image)
	}
	return out, nil
}

// FromBytes validates and prepares one image selected by a browser upload.
// Name is display metadata only; callers must never treat it as a filesystem path.
func FromBytes(name string, data []byte) (Image, error) {
	if len(data) > provider.MaxImageBytes {
		return Image{}, fmt.Errorf("image %q is too large: %d bytes (max %d)", name, len(data), provider.MaxImageBytes)
	}
	mediaType := http.DetectContentType(data)
	if i := strings.IndexByte(mediaType, ';'); i >= 0 {
		mediaType = mediaType[:i]
	}
	if !provider.AllowedImageType(mediaType) {
		return Image{}, fmt.Errorf("image %q has unsupported type %q (want png, jpeg, webp or gif)", name, mediaType)
	}
	return Image{Path: name, MediaType: mediaType, Data: Resize(data, mediaType)}, nil
}
