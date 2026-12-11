package tool

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/browser"
)

func TestBrowserToolValidateURL(t *testing.T) {
	cases := []struct {
		url string
		ok  bool
	}{
		{"https://example.com", true},
		{"http://127.0.0.1:3000/preview", true},
		{"", false},
		{"file:///etc/passwd", false},
		{"ftp://example.com", false},
		{"http://", false},
	}
	for _, c := range cases {
		err := validateURL(c.url)
		if c.ok && err != nil {
			t.Fatalf("validateURL(%q) = %v, want nil", c.url, err)
		}
		if !c.ok && err == nil {
			t.Fatalf("validateURL(%q) = nil, want error", c.url)
		}
	}
}

func TestBrowserToolRejectsBadInput(t *testing.T) {
	ws, err := NewWorkspace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (BrowserTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"action":"dom"}`)); err == nil {
		t.Fatalf("missing url: err = nil, want error")
	}
	if _, err := (BrowserTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"action":"docx","url":"https://example.com"}`)); err == nil {
		t.Fatalf("unknown action: err = nil, want error")
	}
	if _, err := (BrowserTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"action":"screenshot","url":"https://example.com","output":"../escape.png"}`)); err == nil {
		t.Fatalf("escaping output: err = nil, want error")
	}
	if _, err := (BrowserTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"action":"compare","url":"https://example.com"}`)); err == nil {
		t.Fatalf("compare without reference: err = nil, want error")
	}
	if _, err := (BrowserTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"action":"compare","url":"https://example.com","reference":"ref.png","tolerance":300}`)); err == nil {
		t.Fatalf("compare with bad tolerance: err = nil, want error")
	}
}

func TestBrowserToolRender(t *testing.T) {
	if _, err := browser.Find(); err != nil {
		t.Skipf("no headless browser: %v", err)
	}
	dir := t.TempDir()
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html><body><h1>tool-marker</h1></body></html>"))
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	res, err := (BrowserTool{WS: ws}).Run(ctx, json.RawMessage(`{"action":"dom","url":"`+srv.URL+`"}`))
	if err != nil {
		t.Fatalf("dom: %v", err)
	}
	if !strings.Contains(res.Output, "tool-marker") {
		t.Fatalf("dom output = %q, want marker", res.Output)
	}

	res, err = (BrowserTool{WS: ws}).Run(ctx, json.RawMessage(`{"action":"screenshot","url":"`+srv.URL+`","output":"shots/a.png"}`))
	if err != nil {
		t.Fatalf("screenshot: %v", err)
	}
	if !strings.Contains(res.Output, "shots/a.png") {
		t.Fatalf("screenshot output = %q", res.Output)
	}
	b, err := os.ReadFile(filepath.Join(dir, "shots", "a.png"))
	if err != nil {
		t.Fatal(err)
	}
	if len(b) < 8 || string(b[:4]) != "\x89PNG" {
		t.Fatalf("not a PNG (len=%d)", len(b))
	}

	// Compare the rendered page against a reference screenshot: identical
	// captures show no differences; a changed page differs.
	if _, err := (BrowserTool{WS: ws}).Run(ctx, json.RawMessage(`{"action":"screenshot","url":"`+srv.URL+`","output":"ref.png"}`)); err != nil {
		t.Fatalf("reference screenshot: %v", err)
	}
	res, err = (BrowserTool{WS: ws}).Run(ctx, json.RawMessage(`{"action":"compare","url":"`+srv.URL+`","reference":"ref.png","output":"diff.png"}`))
	if err != nil {
		t.Fatalf("compare identical: %v", err)
	}
	if !strings.Contains(res.Output, "pixels differ") || !strings.Contains(res.Output, "diff.png") {
		t.Fatalf("compare output = %q", res.Output)
	}
	if _, err := os.Stat(filepath.Join(dir, "diff.png")); err != nil {
		t.Fatalf("diff image not written: %v", err)
	}
}

func TestBrowserToolConsole(t *testing.T) {
	if _, err := browser.Find(); err != nil {
		t.Skipf("no headless browser: %v", err)
	}
	ws, err := NewWorkspace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html><body><script>console.error("tool-console-marker");</script></body></html>`))
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	res, err := (BrowserTool{WS: ws}).Run(ctx, json.RawMessage(`{"action":"console","url":"`+srv.URL+`"}`))
	if err != nil {
		t.Fatalf("console: %v", err)
	}
	if !strings.Contains(res.Output, "tool-console-marker") {
		t.Fatalf("console output = %q, want marker", res.Output)
	}
}

func TestBrowserToolAssert(t *testing.T) {
	if _, err := browser.Find(); err != nil {
		t.Skipf("no headless browser: %v", err)
	}
	ws, err := NewWorkspace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html><body><h1>Welcome</h1></body></html>"))
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	res, err := (BrowserTool{WS: ws}).Run(ctx, json.RawMessage(`{"action":"assert","url":"`+srv.URL+`","contains":["Welcome"],"notContains":["Error"]}`))
	if err != nil {
		t.Fatalf("assert pass: %v", err)
	}
	if res.IsError || !strings.HasPrefix(res.Output, "PASS") {
		t.Fatalf("assert output = %q isError=%v, want PASS", res.Output, res.IsError)
	}

	res, err = (BrowserTool{WS: ws}).Run(ctx, json.RawMessage(`{"action":"assert","url":"`+srv.URL+`","contains":["Nope"]}`))
	if err != nil {
		t.Fatalf("assert fail: %v", err)
	}
	if !res.IsError || !strings.Contains(res.Output, "missing text: Nope") {
		t.Fatalf("assert output = %q isError=%v, want FAIL", res.Output, res.IsError)
	}
	if _, err := (BrowserTool{WS: ws}).Run(ctx, json.RawMessage(`{"action":"assert","url":"`+srv.URL+`"}`)); err == nil {
		t.Fatalf("assert without checks: err = nil, want error")
	}
}
