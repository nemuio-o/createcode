package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFSImageServesTypesAndRefusesTraversal(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	root := t.TempDir()
	writeServeFile(t, filepath.Join(root, "a.png"), "\x89PNG\r\n\x1a\nfake")
	writeServeFile(t, filepath.Join(root, "b.svg"), `<svg xmlns="http://www.w3.org/2000/svg"></svg>`)
	writeServeFile(t, filepath.Join(root, "readme.txt"), "not an image")
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	get := func(path string) (*http.Response, []byte) {
		t.Helper()
		resp, err := http.Get(ts.URL + "/api/v1/fs/image?cwd=" + urlQuery(root) + "&path=" + urlQuery(path))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp, body
	}

	resp, body := get("a.png")
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("png = %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if !strings.HasPrefix(string(body), "\x89PNG") {
		t.Fatalf("png body = %q", body)
	}

	resp, _ = get("b.svg")
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("svg = %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if !strings.Contains(resp.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("svg CSP = %q, want a sandbox", resp.Header.Get("Content-Security-Policy"))
	}

	if resp, _ := get("../escape.png"); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("traversal = %d, want 400", resp.StatusCode)
	}
	if resp, _ := get("missing.png"); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing = %d, want 404", resp.StatusCode)
	}
	if resp, _ := get("readme.txt"); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("non-image extension = %d, want 400", resp.StatusCode)
	}
}

func TestFSImageRefusesSymlinkEscape(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.png")
	writeServeFile(t, outside, "\x89PNG\r\n\x1a\nfake")
	link := filepath.Join(root, "link.png")
	if err := os.Symlink(outside, link); err != nil {
		t.Skip("symlinks are not available:", err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/fs/image?cwd=" + urlQuery(root) + "&path=link.png")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("symlink escape = %d, want 400", resp.StatusCode)
	}
}

func TestFSImageTooLarge(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	root := t.TempDir()
	path := filepath.Join(root, "huge.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxFSImageBytes + 1); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/fs/image?cwd=" + urlQuery(root) + "&path=huge.png")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize = %d, want 413", resp.StatusCode)
	}
}
