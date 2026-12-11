package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newFetchTool(t *testing.T, allowPrivate bool) *WebFetchTool {
	t.Helper()
	ws, err := NewWorkspace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return &WebFetchTool{WS: ws, AllowPrivate: allowPrivate}
}

func runFetch(t *testing.T, tool *WebFetchTool, args string) (Result, error) {
	t.Helper()
	return tool.Run(context.Background(), json.RawMessage(args))
}

func TestWebFetchHTML(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><head><title>Test &amp; Page</title>
<style>.hidden-marker{color:red}</style></head>
<body><script>var secret="script-marker";</script>
<h1>Heading</h1><p>Hello <b>world</b>.</p><div>Second block</div>
</body></html>`))
	}))
	defer srv.Close()

	res, err := runFetch(t, newFetchTool(t, true), `{"url":"`+srv.URL+`"}`)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Title != "Test & Page" {
		t.Errorf("Title = %q, want %q", res.Title, "Test & Page")
	}
	for _, want := range []string{"Heading", "Hello world.", "Second block"} {
		if !strings.Contains(res.Output, want) {
			t.Errorf("Output missing %q: %q", want, res.Output)
		}
	}
	for _, unwanted := range []string{"script-marker", ".hidden-marker", "<h1>", "<p>", "</div>"} {
		if strings.Contains(res.Output, unwanted) {
			t.Errorf("Output contains %q: %q", unwanted, res.Output)
		}
	}
}

func TestWebFetchSizeCap(t *testing.T) {
	payload := strings.Repeat("a", 5000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte(payload))
	}))
	defer srv.Close()

	res, err := runFetch(t, newFetchTool(t, true), `{"url":"`+srv.URL+`","max_bytes":1000}`)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.HasPrefix(res.Output, strings.Repeat("a", 1000)) {
		t.Errorf("Output does not start with 1000 bytes: len=%d", len(res.Output))
	}
	if !strings.Contains(res.Output, "[truncated at 1000 bytes]") {
		t.Errorf("Output missing truncation note: %q", res.Output[len(res.Output)-60:])
	}
	if strings.Contains(res.Output, strings.Repeat("a", 1001)) {
		t.Errorf("Output was not truncated to 1000 bytes")
	}
}

func TestWebFetchRejectsInvalidURL(t *testing.T) {
	tool := newFetchTool(t, true)
	cases := []struct {
		name string
		url  string
	}{
		{"file scheme", "file:///etc/passwd"},
		{"empty host", "http:///path"},
		{"empty url", ""},
		{"ftp scheme", "ftp://example.com"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			args, _ := json.Marshal(map[string]string{"url": c.url})
			if _, err := runFetch(t, tool, string(args)); err == nil {
				t.Fatalf("Run(%q) = nil error, want rejection", c.url)
			}
		})
	}
}

func TestWebFetchLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("loopback-marker"))
	}))
	defer srv.Close()

	args := `{"url":"` + srv.URL + `"}`
	if _, err := runFetch(t, newFetchTool(t, false), args); err == nil {
		t.Fatalf("Run with AllowPrivate=false = nil error, want rejection")
	} else if !strings.Contains(err.Error(), "non-public") {
		t.Fatalf("Run error = %v, want non-public address rejection", err)
	}

	res, err := runFetch(t, newFetchTool(t, true), args)
	if err != nil {
		t.Fatalf("Run with AllowPrivate=true: %v", err)
	}
	if !strings.Contains(res.Output, "loopback-marker") {
		t.Errorf("Output = %q, want loopback-marker", res.Output)
	}
	if res.Title != "127.0.0.1" {
		t.Errorf("Title = %q, want host fallback 127.0.0.1", res.Title)
	}
}

func TestWebFetchRedirectToLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:1/", http.StatusFound)
	}))
	defer srv.Close()

	// The initial host is a public documentation address; the transport is
	// pointed at the local server so no real network is used.
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, srv.Listener.Addr().String())
		},
	}}
	tool := newFetchTool(t, false)
	tool.Client = client

	_, err := runFetch(t, tool, `{"url":"http://203.0.113.10/"}`)
	if err == nil {
		t.Fatal("Run = nil error, want blocked redirect")
	}
	if !strings.Contains(err.Error(), "redirect blocked") || !strings.Contains(err.Error(), "non-public") {
		t.Fatalf("Run error = %v, want blocked redirect to non-public address", err)
	}
}

func TestWebFetchRejectsBinary(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte{0x00, 0x01, 0x02})
	}))
	defer srv.Close()

	_, err := runFetch(t, newFetchTool(t, true), `{"url":"`+srv.URL+`"}`)
	if err == nil {
		t.Fatal("Run = nil error, want content type rejection")
	}
	if !strings.Contains(err.Error(), "application/octet-stream") {
		t.Fatalf("Run error = %v, want content type in message", err)
	}
}

func TestWebFetchRedirectLimit(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, srv.URL+r.URL.Path+"/x", http.StatusFound)
	}))
	defer srv.Close()

	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, srv.Listener.Addr().String())
		},
	}}
	tool := newFetchTool(t, true)
	tool.Client = client

	_, err := runFetch(t, tool, `{"url":"http://203.0.113.10/"}`)
	if err == nil {
		t.Fatal("Run = nil error, want redirect cap error")
	}
	if !strings.Contains(err.Error(), fmt.Sprintf("stopped after %d redirects", fetchMaxRedirects)) {
		t.Fatalf("Run error = %v, want redirect cap", err)
	}
}
