package main

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
)

const maxDesktopBackupUploadBytes = int64(2 << 30)

// backupExport proxies the authenticated database download as a stream so a
// large SQLite backup is not buffered in the JSON desktop API envelope.
func (b *bridge) backupExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.URL.RawQuery != "" {
		http.Error(w, "query parameters are not supported", http.StatusBadRequest)
		return
	}

	b.mu.RLock()
	base, token := b.baseURL, b.token
	b.mu.RUnlock()
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	started := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v1/backup/export", nil)
	if err != nil {
		http.Error(w, "backup download unavailable", http.StatusBadGateway)
		return
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := b.client.Do(req)
	if err != nil {
		b.recordAPI(http.MethodGet, "/api/v1/backup/export", "", 0, 0, 0, time.Since(started), "transport failure")
		http.Error(w, "server unavailable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	for _, name := range []string{"Content-Type", "Content-Disposition", "Content-Length", "X-Content-SHA256", "X-Request-Id"} {
		if value := resp.Header.Get(name); value != "" {
			w.Header().Set(name, value)
		}
	}
	w.Header().Set("Cache-Control", "no-store, private")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		w.Header().Del("Content-Disposition")
		w.Header().Del("Content-Length")
		w.WriteHeader(resp.StatusCode)
		n, copyErr := io.Copy(w, io.LimitReader(resp.Body, 1<<20))
		message := "server returned an error response"
		if copyErr != nil {
			message = "error response interrupted"
		}
		b.recordAPI(http.MethodGet, "/api/v1/backup/export", resp.Header.Get("X-Request-Id"), resp.StatusCode, 0, n, time.Since(started), message)
		return
	}
	w.WriteHeader(resp.StatusCode)
	n, err := io.Copy(w, resp.Body)
	message := ""
	if err != nil {
		message = "backup download interrupted"
	}
	b.recordAPI(http.MethodGet, "/api/v1/backup/export", resp.Header.Get("X-Request-Id"), resp.StatusCode, 0, n, time.Since(started), message)
}

// backupVerify streams a user-selected SQLite file to the server's temporary,
// read-only integrity-check endpoint. It never stores the file in the desktop.
func (b *bridge) backupVerify(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.URL.RawQuery != "" {
		http.Error(w, "query parameters are not supported", http.StatusBadRequest)
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/vnd.sqlite3" {
		http.Error(w, "SQLite backup content type required", http.StatusUnsupportedMediaType)
		return
	}
	if r.ContentLength > maxDesktopBackupUploadBytes {
		http.Error(w, "backup exceeds the 2 GiB limit", http.StatusRequestEntityTooLarge)
		return
	}

	b.mu.RLock()
	base, token := b.baseURL, b.token
	b.mu.RUnlock()
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	started := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/v1/backup/verify-upload", r.Body)
	if err != nil {
		http.Error(w, "backup verification unavailable", http.StatusBadGateway)
		return
	}
	req.ContentLength = r.ContentLength
	req.Header.Set("Content-Type", "application/vnd.sqlite3")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := b.client.Do(req)
	if err != nil {
		requestBytes := r.ContentLength
		if requestBytes < 0 {
			requestBytes = 0
		}
		b.recordAPI(http.MethodPost, "/api/v1/backup/verify-upload", "", 0, requestBytes, 0, time.Since(started), "backup verification request failed")
		http.Error(w, "backup verification unavailable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if contentType := resp.Header.Get("Content-Type"); contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	w.Header().Set("Cache-Control", "no-store, private")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(resp.StatusCode)
	n, copyErr := io.Copy(w, io.LimitReader(resp.Body, 1<<20))
	message := ""
	if copyErr != nil {
		message = "backup verification response interrupted"
	}
	requestBytes := r.ContentLength
	if requestBytes < 0 {
		requestBytes = 0
	}
	b.recordAPI(http.MethodPost, "/api/v1/backup/verify-upload", resp.Header.Get("X-Request-Id"), resp.StatusCode, requestBytes, n, time.Since(started), message)
}

// backupRestore streams a user-selected, already-verified SQLite backup to a
// new workspace-relative database path. The API enforces confirmation,
// integrity, idempotency and no-overwrite semantics.
func (b *bridge) backupRestore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	query := r.URL.Query()
	if len(query) != 2 || len(query["dest"]) != 1 || len(query["confirm"]) != 1 || strings.TrimSpace(query.Get("dest")) == "" || query.Get("confirm") != "true" {
		http.Error(w, "one relative destination and explicit confirmation are required", http.StatusBadRequest)
		return
	}
	if r.URL.RawQuery == "" {
		http.Error(w, "restore destination is required", http.StatusBadRequest)
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/vnd.sqlite3" {
		http.Error(w, "SQLite backup content type required", http.StatusUnsupportedMediaType)
		return
	}
	if r.ContentLength > maxDesktopBackupUploadBytes {
		http.Error(w, "backup exceeds the 2 GiB limit", http.StatusRequestEntityTooLarge)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxDesktopBackupUploadBytes)
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" {
		http.Error(w, "Idempotency-Key header required", http.StatusBadRequest)
		return
	}

	b.mu.RLock()
	base, token := b.baseURL, b.token
	b.mu.RUnlock()
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Minute)
	defer cancel()
	started := time.Now()
	target := base + "/api/v1/restore?" + query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, r.Body)
	if err != nil {
		http.Error(w, "backup restore unavailable", http.StatusBadGateway)
		return
	}
	req.ContentLength = r.ContentLength
	req.Header.Set("Content-Type", "application/vnd.sqlite3")
	req.Header.Set("Idempotency-Key", key)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := b.client.Do(req)
	if err != nil {
		requestBytes := r.ContentLength
		if requestBytes < 0 {
			requestBytes = 0
		}
		b.recordAPI(http.MethodPost, "/api/v1/restore", "", 0, requestBytes, 0, time.Since(started), "backup restore request failed")
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "backup exceeds the 2 GiB limit", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "backup restore unavailable; check the restore destination before retrying", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if contentType := resp.Header.Get("Content-Type"); contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	if requestID := resp.Header.Get("X-Request-Id"); requestID != "" {
		w.Header().Set("X-Request-Id", requestID)
	}
	if resp.Header.Get("Idempotent-Replay") == "true" {
		w.Header().Set("Idempotent-Replay", "true")
	}
	w.Header().Set("Cache-Control", "no-store, private")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(resp.StatusCode)
	n, copyErr := io.Copy(w, io.LimitReader(resp.Body, 1<<20))
	message := ""
	if copyErr != nil {
		message = "backup restore response interrupted"
	}
	requestBytes := r.ContentLength
	if requestBytes < 0 {
		requestBytes = 0
	}
	b.recordAPI(http.MethodPost, "/api/v1/restore", resp.Header.Get("X-Request-Id"), resp.StatusCode, requestBytes, n, time.Since(started), message)
}
