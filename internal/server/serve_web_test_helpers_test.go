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

	"github.com/nemuio-o/createcode/internal/webui"
)

func newWebTestServer(t *testing.T) (*server, *httptest.Server) {
	t.Helper()
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("<!doctype html><title>web app</title>"), 0o644); err != nil {
		t.Fatal(err)
	}
	static, err := webui.Handler(root, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closer, ok := static.(interface{ Close() error }); ok {
			_ = closer.Close()
		}
	})
	s.web = &webConfig{static: static, baseURL: "http://127.0.0.1:8090"}
	ts := httptest.NewServer(s.webHandler())
	t.Cleanup(ts.Close)
	return s, ts
}

func doRequest(t *testing.T, method, target, body string, headers map[string]string, cookies ...*http.Cookie) *http.Response {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, target, reader)
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func sessionCookieFrom(resp *http.Response) *http.Cookie {
	for _, cookie := range resp.Cookies() {
		if cookie.Name == webSessionCookiePlain || cookie.Name == webSessionCookieSecure {
			return cookie
		}
	}
	return nil
}
