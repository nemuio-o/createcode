package main

import (
	"net/http"
	"strings"
	"sync"
	"time"
)

const maxBridgeDiagnosticEntries = 1000

type bridgeDiagnosticEntry struct {
	At            time.Time `json:"at"`
	Kind          string    `json:"kind"`
	Source        string    `json:"source"`
	RequestID     string    `json:"requestId,omitempty"`
	Method        string    `json:"method,omitempty"`
	Path          string    `json:"path,omitempty"`
	Status        int       `json:"status,omitempty"`
	DurationMS    int64     `json:"durationMs,omitempty"`
	RequestBytes  int64     `json:"requestBytes,omitempty"`
	ResponseBytes int64     `json:"responseBytes,omitempty"`
	Message       string    `json:"message,omitempty"`
}

type bridgeDiagnosticsSnapshot struct {
	Enabled bool                    `json:"enabled"`
	Entries []bridgeDiagnosticEntry `json:"entries"`
}

type bridgeDiagnostics struct {
	mu      sync.Mutex
	enabled bool
	entries []bridgeDiagnosticEntry
}

func newBridgeDiagnostics() *bridgeDiagnostics { return &bridgeDiagnostics{} }

func (d *bridgeDiagnostics) add(entry bridgeDiagnosticEntry) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.enabled {
		return
	}
	entry.At = time.Now().UTC()
	entry.Kind = "api"
	entry.Source = "desktop"
	entry.Path = strings.SplitN(entry.Path, "?", 2)[0]
	if len(entry.Path) > 1024 {
		entry.Path = entry.Path[:1024]
	}
	if len(entry.RequestID) > 128 {
		entry.RequestID = entry.RequestID[:128]
	}
	if entry.Message != "" {
		if len(entry.Message) > 256 {
			entry.Message = entry.Message[:256]
		}
	}
	d.entries = append(d.entries, entry)
	if len(d.entries) > maxBridgeDiagnosticEntries {
		copy(d.entries, d.entries[len(d.entries)-maxBridgeDiagnosticEntries:])
		d.entries = d.entries[:maxBridgeDiagnosticEntries]
	}
}

func (d *bridgeDiagnostics) snapshot() bridgeDiagnosticsSnapshot {
	d.mu.Lock()
	defer d.mu.Unlock()
	return bridgeDiagnosticsSnapshot{Enabled: d.enabled, Entries: append([]bridgeDiagnosticEntry{}, d.entries...)}
}

func (d *bridgeDiagnostics) setEnabled(enabled bool) bridgeDiagnosticsSnapshot {
	d.mu.Lock()
	defer d.mu.Unlock()
	if enabled && !d.enabled {
		d.entries = nil
	}
	d.enabled = enabled
	return bridgeDiagnosticsSnapshot{Enabled: d.enabled, Entries: append([]bridgeDiagnosticEntry{}, d.entries...)}
}

func (b *bridge) diagnostics(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, b.diag.snapshot())
	case http.MethodPut:
		var input struct {
			Enabled bool `json:"enabled"`
		}
		if !decode(w, r, &input) {
			return
		}
		writeJSON(w, http.StatusOK, b.diag.setEnabled(input.Enabled))
	default:
		w.Header().Set("Allow", "GET, PUT")
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (b *bridge) recordAPI(method, path, requestID string, status int, requestBytes, responseBytes int64, duration time.Duration, message string) {
	if b.diag == nil {
		return
	}
	// Desktop-side diagnostics intentionally omit URLs, headers, and payloads.
	b.diag.add(bridgeDiagnosticEntry{
		Method: method, Path: path, RequestID: requestID, Status: status,
		RequestBytes: requestBytes, ResponseBytes: responseBytes,
		DurationMS: duration.Milliseconds(), Message: message,
	})
}
