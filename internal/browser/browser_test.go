package browser

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFindOverrideMissing(t *testing.T) {
	t.Setenv("CREATECODE_BROWSER", filepath.Join(t.TempDir(), "nope"))
	if _, err := Find(); err == nil {
		t.Fatalf("Find with missing override: err = nil, want error")
	}
}

func TestRender(t *testing.T) {
	if _, err := Find(); err != nil {
		t.Skipf("no headless browser: %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<!doctype html><html><body><h1>hello-browser</h1></body></html>"))
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	dom, err := DOM(ctx, srv.URL, Options{})
	if err != nil {
		t.Fatalf("DOM: %v", err)
	}
	if !strings.Contains(dom, "hello-browser") {
		t.Fatalf("DOM = %q, want rendered marker", dom)
	}

	out := filepath.Join(t.TempDir(), "shot.png")
	if err := Screenshot(ctx, srv.URL, out, Options{Width: 640, Height: 480, Wait: time.Second}); err != nil {
		t.Fatalf("Screenshot: %v", err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	png := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
	if len(b) < len(png) || string(b[:len(png)]) != string(png) {
		t.Fatalf("output is not a PNG (len=%d)", len(b))
	}
}

func TestScreenshotEmptyOutput(t *testing.T) {
	if _, err := Find(); err != nil {
		t.Skipf("no headless browser: %v", err)
	}
	if err := Screenshot(context.Background(), "http://127.0.0.1:1", "", Options{}); err == nil {
		t.Fatalf("empty output path: err = nil, want error")
	}
}

func TestWithDefaults(t *testing.T) {
	o := withDefaults(Options{})
	if o.Width != 1280 || o.Height != 800 || o.Wait != DefaultWait {
		t.Fatalf("defaults = %+v", o)
	}
	o = withDefaults(Options{Width: 10, Height: 20, Wait: time.Second})
	if o.Width != 10 || o.Height != 20 || o.Wait != time.Second {
		t.Fatalf("explicit = %+v", o)
	}
}
