package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
)

func TestUpdatesEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	// Missing changelog: empty notes, still 200.
	resp, err := http.Get(ts.URL + "/api/v1/updates?path=" + filepath.Join(t.TempDir(), "nope.md"))
	if err != nil {
		t.Fatal(err)
	}
	var empty struct {
		Current string `json:"current"`
		Notes   []any  `json:"notes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&empty); err != nil || len(empty.Notes) != 0 || empty.Current == "" {
		t.Fatalf("empty = %+v, err = %v", empty, err)
	}
	resp.Body.Close()

	// Changelog is parsed.
	cl := filepath.Join(t.TempDir(), "CHANGELOG.md")
	if err := os.WriteFile(cl, []byte("## 0.0.3 - 2026-10-13\n- add updates\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resp, err = http.Get(ts.URL + "/api/v1/updates?path=" + cl)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Notes []struct {
			Version string `json:"version"`
		} `json:"notes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || len(out.Notes) != 1 || out.Notes[0].Version != "0.0.3" {
		t.Fatalf("notes = %+v, err = %v", out.Notes, err)
	}
	resp.Body.Close()
}

func TestUpdatesAndReleasesRejectDatabaseBackupContent(t *testing.T) {
	const (
		serverToken = "synthetic-updates-server-token"
		readerToken = "synthetic-updates-reader-token"
		adminToken  = "synthetic-updates-admin-token"
	)
	dbPath := filepath.Join(t.TempDir(), "updates.db")
	s := newTestServerAt(t, dbPath, 2, time.Second)
	s.token = serverToken
	for _, token := range []struct{ subject, token, scopes string }{
		{"updates-reader", readerToken, "read"},
		{"updates-admin", adminToken, "read admin"},
	} {
		if err := s.st.SeedAPIToken(t.Context(), token.subject, token.scopes, hashToken(token.token)); err != nil {
			t.Fatal(err)
		}
	}
	sessionID, err := s.st.CreateSession(t.Context(), "fixture", t.TempDir(), "fixture-model")
	if err != nil {
		t.Fatal(err)
	}
	const marker = "updates-backup-disclosure-marker"
	if err := s.st.AppendMessages(t.Context(), sessionID, []provider.Message{{Role: provider.RoleUser, Content: "ordinary text\n## v9.9\n- " + marker}}); err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	t.Chdir(work)
	backup := filepath.Join(work, "fixture.data")
	if err := s.st.Backup(t.Context(), backup); err != nil {
		t.Fatal(err)
	}
	backupBytes, err := os.ReadFile(backup)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "CHANGELOG.md"), backupBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	request := func(path, token string) (int, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, string(data)
	}
	updatesPath := "/api/v1/updates?path=" + url.QueryEscape(backup)
	status, body := request(updatesPath, readerToken)
	if status != http.StatusForbidden || strings.Contains(body, marker) {
		t.Fatalf("non-admin updates read = %d, disclosure=%t; want 403 without marker", status, strings.Contains(body, marker))
	}
	status, body = request("/api/v1/releases", readerToken)
	if status != http.StatusForbidden || strings.Contains(body, marker) {
		t.Fatalf("non-admin releases read = %d, disclosure=%t; want 403 without marker", status, strings.Contains(body, marker))
	}
	for _, path := range []string{updatesPath, "/api/v1/releases"} {
		status, body = request(path, adminToken)
		if status != http.StatusOK || !strings.Contains(body, marker) {
			t.Fatalf("admin changelog read %q = %d, marker=%t; want 200 with marker", path, status, strings.Contains(body, marker))
		}
	}
}
