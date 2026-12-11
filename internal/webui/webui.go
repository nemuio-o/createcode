// Package webui serves the CreateCode web application for `createcode serve --web`.
//
// Static files are read through os.Root so that traversal, absolute paths,
// symlink escapes, dot-files, backslashes and NUL bytes cannot leave the root
// directory. The package also serves the one-time pairing interstitial that
// removes a pairing token from the address bar and posts it to the server.
package webui

import (
	_ "embed"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	// contentSecurityPolicy is the exact policy required by the trust-boundary
	// specification for every static response.
	contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; media-src 'self' blob:; connect-src 'self'; font-src 'self' data:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

	permissionsPolicy = "camera=(), geolocation=(), microphone=(self)"
	hstsValue         = "max-age=31536000"
)

//go:embed assets/pair.html
var pairHTML []byte

//go:embed assets/pair.js
var pairJS []byte

// Resolve returns the directory that contains the web application. It prefers
// the explicit flag, then CREATECODE_WEB_ROOT, then <executable dir>/web, then
// ./desktop/frontend/dist. The chosen directory must contain index.html.
func Resolve(flagRoot string) (string, error) {
	if root := strings.TrimSpace(flagRoot); root != "" {
		return requireIndex(root, "--web-root")
	}
	if root := strings.TrimSpace(os.Getenv("CREATECODE_WEB_ROOT")); root != "" {
		return requireIndex(root, "CREATECODE_WEB_ROOT")
	}
	var candidates []string
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "web"))
		// Package managers start the binary through a symlink (Homebrew's
		// bin/, the /usr/bin entries of the .deb/.rpm, winget's Links folder);
		// the web UI sits next to the real file. Linux already resolves the
		// link in os.Executable, macOS and Windows may not.
		if real, err := filepath.EvalSymlinks(exe); err == nil && filepath.Dir(real) != filepath.Dir(exe) {
			candidates = append(candidates, filepath.Join(filepath.Dir(real), "web"))
		}
	}
	candidates = append(candidates, filepath.Join("desktop", "frontend", "dist"))
	for _, candidate := range candidates {
		if hasIndex(candidate) {
			return candidate, nil
		}
	}
	return "", errors.New("web root not found: pass --web-root, set CREATECODE_WEB_ROOT, or build desktop/frontend/dist (the directory must contain index.html)")
}

func requireIndex(root, source string) (string, error) {
	clean := filepath.Clean(root)
	info, err := os.Stat(clean)
	if err != nil {
		return "", fmt.Errorf("%s %s: %w", source, root, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s %s is not a directory", source, root)
	}
	if !hasIndex(clean) {
		return "", fmt.Errorf("%s %s does not contain index.html", source, root)
	}
	return clean, nil
}

func hasIndex(root string) bool {
	if root == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(root, "index.html"))
	return err == nil && !info.IsDir()
}

// Handler returns the static handler for root. When tls is true, responses are
// served over HTTPS and carry Strict-Transport-Security.
func Handler(root string, tls bool) (http.Handler, error) {
	trimmed := strings.TrimSpace(root)
	if trimmed == "" {
		return nil, errors.New("web root is required")
	}
	clean := filepath.Clean(trimmed)
	info, err := os.Stat(clean)
	if err != nil {
		return nil, fmt.Errorf("web root %s: %w", root, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("web root %s is not a directory", root)
	}
	if !hasIndex(clean) {
		return nil, fmt.Errorf("web root %s does not contain index.html", root)
	}
	opened, err := os.OpenRoot(clean)
	if err != nil {
		return nil, fmt.Errorf("web root %s: %w", root, err)
	}
	return &staticHandler{root: opened, tls: tls}, nil
}

type staticHandler struct {
	root *os.Root
	tls  bool
}

// Close releases the directory handle held by the handler. Servers keep it open
// for their lifetime; tests close it so temporary directories can be removed.
func (h *staticHandler) Close() error {
	if h.root == nil {
		return nil
	}
	return h.root.Close()
}

func (h *staticHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.setSecurityHeaders(w, r)
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	switch r.URL.Path {
	case "/_createcode/pair.html":
		h.servePairHTML(w, r)
		return
	case "/_createcode/pair.js":
		h.servePairJS(w, r)
		return
	}
	if r.URL.Path == "/" && r.URL.Query().Get("pair") != "" {
		h.servePairHTML(w, r)
		return
	}
	if reservedPath(r.URL.Path) {
		http.NotFound(w, r)
		return
	}
	name, ok := cleanPath(r.URL.Path)
	if !ok {
		http.NotFound(w, r)
		return
	}
	h.serveFile(w, r, name)
}

func (h *staticHandler) setSecurityHeaders(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
	w.Header().Set("Permissions-Policy", permissionsPolicy)
	// The same handler serves the loopback and tailnet listeners, so HSTS also
	// follows the actual transport of each request.
	if h.tls || r.TLS != nil {
		w.Header().Set("Strict-Transport-Security", hstsValue)
	}
}

func (h *staticHandler) servePairHTML(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(pairHTML)
	}
}

func (h *staticHandler) servePairJS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(pairJS)
	}
}

func (h *staticHandler) serveFile(w http.ResponseWriter, r *http.Request, name string) {
	f, info, ok := h.openFile(name)
	final := name
	if !ok {
		if path.Ext(name) != "" {
			http.NotFound(w, r)
			return
		}
		final = "index.html"
		f, info, ok = h.openFile(final)
		if !ok {
			http.NotFound(w, r)
			return
		}
	}
	defer f.Close()

	switch {
	case final != name:
		w.Header().Set("Cache-Control", "no-store")
	case final == "index.html":
		w.Header().Set("Cache-Control", "no-store")
	case final == "sw.js":
		// Service worker updates must be discovered immediately, and the worker
		// is allowed to control the whole origin.
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Service-Worker-Allowed", "/")
	case final == "manifest.webmanifest":
		w.Header().Set("Cache-Control", "no-cache")
	case strings.HasPrefix(final, "assets/"):
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	w.Header().Set("Content-Type", contentTypeFor(final))
	http.ServeContent(w, r, final, info.ModTime(), f)
}

func (h *staticHandler) openFile(name string) (*os.File, os.FileInfo, bool) {
	f, err := h.root.Open(name)
	if err != nil {
		return nil, nil, false
	}
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		_ = f.Close()
		return nil, nil, false
	}
	return f, info, true
}

func contentTypeFor(name string) string {
	if value := contentTypes[strings.ToLower(path.Ext(name))]; value != "" {
		return value
	}
	if value := mime.TypeByExtension(path.Ext(name)); value != "" {
		return value
	}
	return "application/octet-stream"
}

var contentTypes = map[string]string{
	".html":        "text/html; charset=utf-8",
	".htm":         "text/html; charset=utf-8",
	".js":          "text/javascript; charset=utf-8",
	".mjs":         "text/javascript; charset=utf-8",
	".css":         "text/css; charset=utf-8",
	".json":        "application/json",
	".map":         "application/json",
	".svg":         "image/svg+xml",
	".png":         "image/png",
	".jpg":         "image/jpeg",
	".jpeg":        "image/jpeg",
	".gif":         "image/gif",
	".webp":        "image/webp",
	".ico":         "image/x-icon",
	".woff":        "font/woff",
	".woff2":       "font/woff2",
	".ttf":         "font/ttf",
	".otf":         "font/otf",
	".wasm":        "application/wasm",
	".txt":         "text/plain; charset=utf-8",
	".webmanifest": "application/manifest+json",
	".pdf":         "application/pdf",
}

// reservedPath reports whether an API prefix must never be answered by the
// static layer.
func reservedPath(value string) bool {
	switch value {
	case "/api", "/desktop-api", "/mcp", "/health", "/ui", "/share":
		return true
	}
	return strings.HasPrefix(value, "/api/") ||
		strings.HasPrefix(value, "/desktop-api/") ||
		strings.HasPrefix(value, "/share/")
}

// cleanPath validates and normalises a request path into a slash-separated
// name relative to the web root.
func cleanPath(raw string) (string, bool) {
	if raw == "" || raw[0] != '/' {
		return "", false
	}
	if strings.ContainsAny(raw, "\\\x00") {
		return "", false
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f || r == ':' {
			return "", false
		}
	}
	trimmed := strings.TrimPrefix(raw, "/")
	trimmed = strings.TrimSuffix(trimmed, "/")
	if trimmed == "" {
		return "index.html", true
	}
	if strings.Contains(trimmed, "//") {
		return "", false
	}
	for _, segment := range strings.Split(trimmed, "/") {
		if segment == "" || segment == "." || segment == ".." || strings.HasPrefix(segment, ".") {
			return "", false
		}
	}
	return trimmed, true
}
