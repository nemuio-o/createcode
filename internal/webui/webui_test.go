package webui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func newWebRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "index.html"), "<!doctype html><title>createcode app</title>")
	writeTestFile(t, filepath.Join(root, "assets", "app-abc123.js"), "console.log('app');")
	writeTestFile(t, filepath.Join(root, "sw.js"), "self.addEventListener('install', () => {});")
	writeTestFile(t, filepath.Join(root, "manifest.webmanifest"), `{"name":"CreateCode"}`)
	writeTestFile(t, filepath.Join(root, "favicon.ico"), "icon")
	return root
}

func writeTestFile(t *testing.T, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustHandler(t *testing.T, root string, tls bool) http.Handler {
	t.Helper()
	h, err := Handler(root, tls)
	if err != nil {
		t.Fatalf("Handler: %v", err)
	}
	t.Cleanup(func() {
		if closer, ok := h.(interface{ Close() error }); ok {
			_ = closer.Close()
		}
	})
	return h
}

func serveStatic(t *testing.T, root string, tls bool, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	h := mustHandler(t, root, tls)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestStaticTraversalIsRejected(t *testing.T) {
	root := newWebRoot(t)
	cases := []struct {
		name   string
		target string
	}{
		{"parent", "/../secret"},
		{"encoded parent", "/%2e%2e/secret"},
		{"encoded slash parent", "/%2e%2e%2fsecret"},
		{"backslash", "/..%5csecret"},
		{"nul", "/%00index.html"},
		{"double slash", "/%2fetc/passwd"},
		{"drive letter", "/C:/Windows/win.ini"},
		{"dot file", "/.env"},
		{"dot directory", "/.git/config"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := serveStatic(t, root, false, http.MethodGet, tc.target)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("%s = %d, want 404", tc.target, rec.Code)
			}
		})
	}
}

func TestStaticSymlinkEscapeIsRejected(t *testing.T) {
	if runtime.GOOS == "windows" {
		// Creating symlinks on Windows needs privileges; skip when unavailable.
		if err := os.Symlink(os.TempDir(), filepath.Join(t.TempDir(), "probe")); err != nil {
			t.Skip("symlink creation is not available")
		}
	}
	outside := t.TempDir()
	writeTestFile(t, filepath.Join(outside, "secret.txt"), "secret")
	root := newWebRoot(t)
	link := filepath.Join(root, "escape.txt")
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), link); err != nil {
		t.Skipf("symlink creation is not available: %v", err)
	}
	rec := serveStatic(t, root, false, http.MethodGet, "/escape.txt")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("symlink escape = %d, want 404", rec.Code)
	}
}

func TestStaticSPAFallback(t *testing.T) {
	root := newWebRoot(t)
	for _, target := range []string{"/", "/sessions", "/sessions/123", "/sessions/123/"} {
		rec := serveStatic(t, root, false, http.MethodGet, target)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d, want 200", target, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "createcode app") {
			t.Fatalf("%s did not serve index.html: %q", target, rec.Body.String())
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Fatalf("%s Cache-Control = %q, want no-store", target, got)
		}
	}
}

func TestStaticMissingAssetIsNotFound(t *testing.T) {
	root := newWebRoot(t)
	rec := serveStatic(t, root, false, http.MethodGet, "/assets/missing.js")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing asset = %d, want 404", rec.Code)
	}
	rec = serveStatic(t, root, false, http.MethodGet, "/missing.json")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing json = %d, want 404", rec.Code)
	}
}

func TestStaticReservedPrefixesAreNotServed(t *testing.T) {
	root := newWebRoot(t)
	for _, target := range []string{"/api/v1/sessions", "/desktop-api/connection", "/mcp", "/health", "/ui", "/share/token"} {
		rec := serveStatic(t, root, false, http.MethodGet, target)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s = %d, want 404", target, rec.Code)
		}
	}
}

func TestStaticSecurityAndCacheHeaders(t *testing.T) {
	root := newWebRoot(t)
	h := mustHandler(t, root, true)
	hstsDisabled := mustHandler(t, root, false)

	cases := []struct {
		name        string
		handler     http.Handler
		target      string
		cache       string
		contentType string
		hsts        bool
	}{
		{"index", h, "/", "no-store", "text/html; charset=utf-8", true},
		{"asset", h, "/assets/app-abc123.js", "public, max-age=31536000, immutable", "text/javascript; charset=utf-8", true},
		{"plain index", hstsDisabled, "/", "no-store", "text/html; charset=utf-8", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			tc.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.target, nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			wantHeaders := map[string]string{
				"Content-Security-Policy":    contentSecurityPolicy,
				"X-Content-Type-Options":     "nosniff",
				"Referrer-Policy":            "no-referrer",
				"X-Frame-Options":            "DENY",
				"Cross-Origin-Opener-Policy": "same-origin",
				"Permissions-Policy":         permissionsPolicy,
				"Cache-Control":              tc.cache,
				"Content-Type":               tc.contentType,
			}
			for name, want := range wantHeaders {
				if got := rec.Header().Get(name); got != want {
					t.Errorf("%s = %q, want %q", name, got, want)
				}
			}
			got := rec.Header().Get("Strict-Transport-Security")
			if tc.hsts && got != hstsValue {
				t.Errorf("Strict-Transport-Security = %q, want %q", got, hstsValue)
			}
			if !tc.hsts && got != "" {
				t.Errorf("Strict-Transport-Security = %q, want empty", got)
			}
		})
	}
}

func TestServiceWorkerAndManifestHeaders(t *testing.T) {
	root := newWebRoot(t)
	h := mustHandler(t, root, false)

	sw := httptest.NewRecorder()
	h.ServeHTTP(sw, httptest.NewRequest(http.MethodGet, "/sw.js", nil))
	if sw.Code != http.StatusOK {
		t.Fatalf("/sw.js = %d, want 200", sw.Code)
	}
	if got := sw.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("/sw.js Cache-Control = %q, want no-cache", got)
	}
	if got := sw.Header().Get("Service-Worker-Allowed"); got != "/" {
		t.Errorf("/sw.js Service-Worker-Allowed = %q, want /", got)
	}
	if got := sw.Header().Get("Content-Type"); got != "text/javascript; charset=utf-8" {
		t.Errorf("/sw.js Content-Type = %q", got)
	}
	if got := sw.Header().Get("Content-Security-Policy"); got != contentSecurityPolicy {
		t.Errorf("/sw.js lost the security headers")
	}

	manifest := httptest.NewRecorder()
	h.ServeHTTP(manifest, httptest.NewRequest(http.MethodGet, "/manifest.webmanifest", nil))
	if manifest.Code != http.StatusOK {
		t.Fatalf("/manifest.webmanifest = %d, want 200", manifest.Code)
	}
	if got := manifest.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("/manifest.webmanifest Cache-Control = %q, want no-cache", got)
	}
	if got := manifest.Header().Get("Service-Worker-Allowed"); got != "" {
		t.Errorf("/manifest.webmanifest Service-Worker-Allowed = %q, want empty", got)
	}
	if got := manifest.Header().Get("Content-Type"); got != "application/manifest+json" {
		t.Errorf("/manifest.webmanifest Content-Type = %q", got)
	}
	if got := manifest.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("/manifest.webmanifest lost the security headers")
	}
}

func TestPairInterstitial(t *testing.T) {
	root := newWebRoot(t)
	h := mustHandler(t, root, false)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/?pair=abc123", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("pair page = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"Certificate Transparency", "Tailscale", "pair.js", "人名"} {
		if !strings.Contains(body, want) {
			t.Errorf("pair page missing %q", want)
		}
	}
	if got := rec.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Errorf("pair page Content-Type = %q", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("pair page Cache-Control = %q, want no-store", got)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_createcode/pair.js", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("pair.js = %d, want 200", rec.Code)
	}
	script := rec.Body.String()
	for _, want := range []string{"history.replaceState", `credentials: "same-origin"`, "/desktop-api/pair", "location.replace"} {
		if !strings.Contains(script, want) {
			t.Errorf("pair.js missing %q", want)
		}
	}
	if got := rec.Header().Get("Content-Type"); got != "text/javascript; charset=utf-8" {
		t.Errorf("pair.js Content-Type = %q", got)
	}
}

func TestPlainRootWithoutPairServesIndex(t *testing.T) {
	root := newWebRoot(t)
	rec := serveStatic(t, root, false, http.MethodGet, "/")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "createcode app") {
		t.Fatalf("plain root = %d %q", rec.Code, rec.Body.String())
	}
}

func TestResolve(t *testing.T) {
	t.Run("flag", func(t *testing.T) {
		root := t.TempDir()
		writeTestFile(t, filepath.Join(root, "index.html"), "index")
		got, err := Resolve(root)
		if err != nil {
			t.Fatal(err)
		}
		if got != filepath.Clean(root) {
			t.Fatalf("Resolve = %q, want %q", got, filepath.Clean(root))
		}
	})
	t.Run("environment", func(t *testing.T) {
		root := t.TempDir()
		writeTestFile(t, filepath.Join(root, "index.html"), "index")
		t.Setenv("CREATECODE_WEB_ROOT", root)
		got, err := Resolve("")
		if err != nil {
			t.Fatal(err)
		}
		if got != filepath.Clean(root) {
			t.Fatalf("Resolve = %q, want %q", got, filepath.Clean(root))
		}
	})
	t.Run("default candidate", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "desktop", "frontend", "dist", "index.html"), "index")
		t.Chdir(dir)
		got, err := Resolve("")
		if err != nil {
			t.Fatal(err)
		}
		if got != filepath.Join("desktop", "frontend", "dist") {
			t.Fatalf("Resolve = %q", got)
		}
	})
	t.Run("dot root", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "index.html"), "index")
		t.Chdir(dir)
		h, err := Handler(".", false)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if closer, ok := h.(interface{ Close() error }); ok {
				_ = closer.Close()
			}
		}()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("dot root = %d, want 200", rec.Code)
		}
	})
	t.Run("missing index", func(t *testing.T) {
		if _, err := Resolve(t.TempDir()); err == nil {
			t.Fatal("Resolve accepted a directory without index.html")
		}
	})
	t.Run("handler requires index", func(t *testing.T) {
		if _, err := Handler(t.TempDir(), false); err == nil {
			t.Fatal("Handler accepted a directory without index.html")
		}
	})
}
