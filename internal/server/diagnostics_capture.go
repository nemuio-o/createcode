package server

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

const maxDiagnosticBody = 4096
const maxDiagnosticLog = 4096

var diagnosticSecretKey = regexp.MustCompile(`(?i)(authorization|cookie|set-cookie|password|passphrase|secret|token|api[_-]?key|credential)`)
var diagnosticJSONSecretText = regexp.MustCompile(`(?i)(["'](authorization|proxy-authorization|cookie|set-cookie|password|passphrase|secret|token|api[_-]?key|credential)["']\s*:\s*)("([^"\\]|\\.)*"?|'([^'\\]|\\.)*'?|[^,\s}\]]+)`)
var diagnosticSecretText = regexp.MustCompile(`(?i)(?:(\b(?:authorization|proxy-authorization)\s*[:=]\s*(?:bearer\s+)?|\bbearer\s+|\b(?:api[_-]?key|access[_-]?token|refresh[_-]?token|token|password|passphrase|secret|credential)\s*[:=]\s*)(?:"[^"\r\n]*"|'[^'\r\n]*'|[^\s,;"}]+)|(\b(?:cookie|set-cookie)\s*[:=]\s*)[^\r\n]*)`)

type diagnosticEntry struct {
	At            time.Time `json:"at"`
	Kind          string    `json:"kind"`
	InProgress    bool      `json:"inProgress,omitempty"`
	RequestID     string    `json:"requestId,omitempty"`
	Method        string    `json:"method,omitempty"`
	Path          string    `json:"path,omitempty"`
	Status        int       `json:"status,omitempty"`
	DurationMS    int64     `json:"durationMs,omitempty"`
	RequestBytes  int64     `json:"requestBytes,omitempty"`
	ResponseBytes int64     `json:"responseBytes,omitempty"`
	RequestBody   string    `json:"requestBody,omitempty"`
	ResponseBody  string    `json:"responseBody,omitempty"`
	Truncated     bool      `json:"truncated,omitempty"`
	Message       string    `json:"message,omitempty"`
}

type diagnosticBuffer struct {
	mu      sync.Mutex
	enabled bool
	entries []diagnosticEntry
}

func newDiagnostics() *diagnosticBuffer { return &diagnosticBuffer{} }

func diagnosticLogOutput(stderr io.Writer, diag *diagnosticBuffer) io.Writer {
	return io.MultiWriter(stderr, diag)
}

func (d *diagnosticBuffer) enabledNow() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.enabled
}

func (d *diagnosticBuffer) add(entry diagnosticEntry) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.enabled {
		return
	}
	entry.At = time.Now().UTC()
	if entry.Kind == "api" && entry.RequestID != "" {
		for i := len(d.entries) - 1; i >= 0; i-- {
			if d.entries[i].Kind == "api" && d.entries[i].RequestID == entry.RequestID {
				d.entries[i] = entry
				return
			}
		}
	}
	d.entries = append(d.entries, entry)
	if len(d.entries) > 1000 {
		copy(d.entries, d.entries[len(d.entries)-1000:])
		d.entries = d.entries[:1000]
	}
}

func (d *diagnosticBuffer) Write(p []byte) (int, error) {
	line := strings.TrimSpace(string(p))
	if line != "" {
		entry := diagnosticEntry{Kind: "server", Message: redactDiagnosticText(line)}
		if len(entry.Message) > maxDiagnosticLog {
			entry.Message = entry.Message[:maxDiagnosticLog]
			entry.Truncated = true
		}
		d.add(entry)
	}
	return len(p), nil
}

func (d *diagnosticBuffer) snapshot() (bool, []diagnosticEntry) {
	d.mu.Lock()
	defer d.mu.Unlock()
	entries := append([]diagnosticEntry{}, d.entries...)
	return d.enabled, entries
}

type diagnosticResponseWriter struct {
	http.ResponseWriter
	status    int
	bytes     int64
	body      []byte
	truncated bool
	progress  func()
}

func (w *diagnosticResponseWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *diagnosticResponseWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(data)
	w.bytes += int64(n)
	if len(w.body) < maxDiagnosticBody {
		remaining := maxDiagnosticBody - len(w.body)
		if n > remaining {
			w.truncated = true
		}
		if n > 0 {
			w.body = append(w.body, data[:min(n, remaining)]...)
		}
	} else if n > 0 {
		w.truncated = true
	}
	return n, err
}

func (w *diagnosticResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *diagnosticResponseWriter) Flush() {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
	if w.progress != nil {
		w.progress()
	}
}

func (s *server) diagnosticRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.diag == nil || !s.diag.enabledNow() || !strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api/v1/diagnostics" || r.URL.Path == "/api/v1/diagnostics/requests" || strings.HasPrefix(r.URL.Path, "/api/v1/providers/") || r.URL.Path == "/api/v1/web/pairings" {
			next.ServeHTTP(w, r)
			return
		}
		started := time.Now()
		tracked := &diagnosticResponseWriter{ResponseWriter: w}
		request := &diagnosticRequestBody{ReadCloser: r.Body}
		if r.Body != nil {
			r.Body = request
		}
		completed := false
		entry := func(inProgress bool) diagnosticEntry {
			status := tracked.status
			if status == 0 {
				status = http.StatusOK
				if !completed && !inProgress {
					status = http.StatusInternalServerError
				}
			}
			requestBytes := request.bytes
			if r.ContentLength >= 0 {
				requestBytes = r.ContentLength
			}
			path := r.URL.Path
			if len(path) > 1024 {
				path = path[:1024]
			}
			return diagnosticEntry{
				Kind: "api", InProgress: inProgress, RequestID: w.Header().Get("X-Request-Id"), Method: r.Method,
				Path: path, Status: status, DurationMS: time.Since(started).Milliseconds(),
				RequestBytes: requestBytes, ResponseBytes: tracked.bytes,
				RequestBody:  redactDiagnosticBody(request.body, r.Header.Get("Content-Type")),
				ResponseBody: redactDiagnosticBody(tracked.body, w.Header().Get("Content-Type")),
				Truncated:    request.truncated || tracked.truncated || r.ContentLength > int64(len(request.body)) || len(r.URL.Path) > len(path),
			}
		}
		tracked.progress = func() { s.diag.add(entry(true)) }
		defer func() {
			s.diag.add(entry(false))
		}()
		next.ServeHTTP(tracked, r)
		completed = true
	})
}

type diagnosticRequestBody struct {
	io.ReadCloser
	body      []byte
	bytes     int64
	truncated bool
}

func (r *diagnosticRequestBody) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	r.bytes += int64(n)
	if len(r.body) < maxDiagnosticBody {
		remaining := maxDiagnosticBody - len(r.body)
		if n > remaining {
			r.truncated = true
		}
		if n > 0 {
			r.body = append(r.body, p[:min(n, remaining)]...)
		}
	} else if n > 0 {
		r.truncated = true
	}
	return n, err
}

func redactDiagnosticBody(body []byte, contentType string) string {
	if len(body) == 0 || !(strings.Contains(contentType, "json") || strings.HasPrefix(contentType, "text/")) {
		return ""
	}
	var value any
	if json.Unmarshal(body, &value) == nil {
		redactDiagnosticValue(value)
		encoded, err := json.Marshal(value)
		if err == nil {
			return string(encoded)
		}
	}
	return redactDiagnosticText(string(body))
}

func redactDiagnosticValue(value any) any {
	switch item := value.(type) {
	case string:
		return redactDiagnosticText(item)
	case map[string]any:
		for key, child := range item {
			if diagnosticSecretKey.MatchString(key) {
				item[key] = "[REDACTED]"
				continue
			}
			item[key] = redactDiagnosticValue(child)
		}
	case []any:
		for index, child := range item {
			item[index] = redactDiagnosticValue(child)
		}
	}
	return value
}

func redactDiagnosticText(value string) string {
	trimmed := strings.TrimSpace(value)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		var parsed any
		if json.Unmarshal([]byte(trimmed), &parsed) == nil {
			parsed = redactDiagnosticValue(parsed)
			if encoded, err := json.Marshal(parsed); err == nil {
				return string(encoded)
			}
		}
	}
	value = diagnosticJSONSecretText.ReplaceAllString(value, `$1"[REDACTED]"`)
	return diagnosticSecretText.ReplaceAllString(value, "$1$2[REDACTED]")
}

func (s *server) handleDiagnosticCapture(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		enabled, entries := s.diag.snapshot()
		writeJSON(w, http.StatusOK, map[string]any{"enabled": enabled, "entries": entries})
	case http.MethodPut:
		var input struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&input); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid body", "expected an enabled boolean")
			return
		}
		s.diag.mu.Lock()
		if input.Enabled && !s.diag.enabled {
			s.diag.entries = nil
		}
		s.diag.enabled = input.Enabled
		s.diag.mu.Unlock()
		enabled, entries := s.diag.snapshot()
		writeJSON(w, http.StatusOK, map[string]any{"enabled": enabled, "entries": entries})
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or PUT")
	}
}
