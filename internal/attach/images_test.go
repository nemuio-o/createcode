package attach

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
)

const pngBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

func writeTestPNG(t *testing.T, path string) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(pngBase64)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return data
}

func TestLoadImages(t *testing.T) {
	root := t.TempDir()
	data := writeTestPNG(t, filepath.Join(root, "a.png"))
	images, err := LoadImages(root, []string{"a.png"})
	if err != nil {
		t.Fatal(err)
	}
	if len(images) != 1 || images[0].MediaType != "image/png" || string(images[0].Data) != string(data) {
		t.Fatalf("images = %+v", images)
	}
	part := images[0].ContentPart()
	if part.Type != provider.PartImageBase64 || part.MediaType != "image/png" {
		t.Fatalf("part = %+v", part)
	}
}

func TestLoadImagesRejectsNonImage(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("not an image"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadImages(root, []string{"a.txt"}); err == nil || !strings.Contains(err.Error(), "unsupported type") {
		t.Fatalf("err = %v", err)
	}
}

func TestLoadImagesRejectsOversize(t *testing.T) {
	root := t.TempDir()
	data := make([]byte, provider.MaxImageBytes+1)
	copy(data, []byte("\x89PNG\r\n\x1a\n"))
	if err := os.WriteFile(filepath.Join(root, "big.png"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadImages(root, []string{"big.png"}); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("err = %v", err)
	}
}

func TestLoadImagesConfinesToWorkspace(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	writeTestPNG(t, filepath.Join(outside, "secret.png"))
	if _, err := LoadImages(root, []string{"../secret.png"}); err == nil || !strings.Contains(err.Error(), "escape") {
		t.Fatalf("err = %v", err)
	}
	if _, err := LoadImages(root, []string{filepath.Join(outside, "secret.png")}); err == nil {
		t.Fatal("absolute path outside root accepted")
	}
}
