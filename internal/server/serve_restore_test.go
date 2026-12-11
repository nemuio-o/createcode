package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/session"
)

func TestRestoreEndpoint(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	liveDB := filepath.Join(dir, "live.db")
	t.Setenv("CREATECODE_DB", liveDB)
	s := newTestServerAt(t, liveDB, 2, time.Second)
	ctx := t.Context()
	sessionID, err := s.st.CreateSession(ctx, "restore fixture", "/workspace", "model")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.AppendMessages(ctx, sessionID, []provider.Message{{Role: provider.RoleUser, Content: "keep me"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.st.UpsertProject(ctx, "/projects/restore", "restore"); err != nil {
		t.Fatal(err)
	}
	if err := s.st.SetProjectAssociation(ctx, sessionID, "/projects/restore"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.st.AddDiffComment(ctx, session.DiffComment{SessionID: sessionID, File: "main.go", Line: 3, Side: "new", Author: "user", Body: "keep comment"}); err != nil {
		t.Fatal(err)
	}
	wantSessions, wantMessages, err := s.st.Counts(ctx)
	if err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	// Compose the product export and restore routes instead of creating the
	// intermediate backup through the storage layer directly.
	exportResp, err := http.Get(ts.URL + "/api/v1/backup/export")
	if err != nil {
		t.Fatal(err)
	}
	backup, readErr := io.ReadAll(exportResp.Body)
	exportResp.Body.Close()
	if readErr != nil {
		t.Fatal(readErr)
	}
	if exportResp.StatusCode != http.StatusOK {
		t.Fatalf("backup export = %d, want 200", exportResp.StatusCode)
	}
	if err := os.WriteFile(filepath.Join(dir, "backup.db"), backup, 0o600); err != nil {
		t.Fatal(err)
	}

	post := func(body string) *http.Response {
		resp, err := postIdem(t, ts.URL+"/api/v1/restore", body)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	// Missing confirm is 400.
	if r := post(`{"path":"backup.db","dest":"restored.db"}`); r.StatusCode != http.StatusBadRequest {
		t.Fatalf("no confirm = %d, want 400", r.StatusCode)
	}
	// Restore copies a verified backup using paths relative to the workspace.
	r := post(`{"path":"backup.db","dest":"restored.db","confirm":true}`)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("restore = %d, want 200", r.StatusCode)
	}
	if err := session.VerifySQLite(filepath.Join(dir, "restored.db")); err != nil {
		t.Fatalf("restored file invalid: %v", err)
	}
	// A different pre-existing destination must also be preserved; only the
	// active-database guard is not enough to make this restore non-destructive.
	existingPath := filepath.Join(dir, "existing.db")
	if err := os.WriteFile(existingPath, []byte("preserve this file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := post(`{"path":"backup.db","dest":"existing.db","confirm":true}`); r.StatusCode != http.StatusConflict {
		t.Fatalf("existing destination = %d, want 409", r.StatusCode)
	}
	if contents, err := os.ReadFile(existingPath); err != nil || string(contents) != "preserve this file" {
		t.Fatalf("existing destination contents = %q, err = %v", contents, err)
	}
	if leftovers, err := filepath.Glob(filepath.Join(dir, ".createcode-restore-*.tmp")); err != nil || len(leftovers) != 0 {
		t.Fatalf("restore temporary files = %v, err = %v", leftovers, err)
	}

	postUpload := func(destination string, confirmed bool, content []byte, key string) *http.Response {
		t.Helper()
		confirm := "true"
		if !confirmed {
			confirm = "false"
		}
		query := url.Values{"dest": {destination}, "confirm": {confirm}}
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/restore?"+query.Encode(), bytes.NewReader(content))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/vnd.sqlite3")
		req.Header.Set("Idempotency-Key", key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	// A selected backup is streamed to a separate, new file. Reusing the same
	// key and request replays the result; changing the destination is a 422.
	const uploadKey = "restore-upload-idempotency"
	uploaded := postUpload("restored-upload.db", true, backup, uploadKey)
	if uploaded.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(uploaded.Body)
		uploaded.Body.Close()
		t.Fatalf("binary restore = %d: %s", uploaded.StatusCode, body)
	}
	uploaded.Body.Close()
	uploadReplay := postUpload("restored-upload.db", true, backup, uploadKey)
	if uploadReplay.StatusCode != http.StatusOK || uploadReplay.Header.Get("Idempotent-Replay") != "true" {
		body, _ := io.ReadAll(uploadReplay.Body)
		uploadReplay.Body.Close()
		t.Fatalf("binary restore replay = %d replay=%q: %s", uploadReplay.StatusCode, uploadReplay.Header.Get("Idempotent-Replay"), body)
	}
	uploadReplay.Body.Close()
	changedDestination := postUpload("different-restore.db", true, backup, uploadKey)
	if changedDestination.StatusCode != http.StatusUnprocessableEntity {
		changedDestination.Body.Close()
		t.Fatalf("same key with changed destination = %d, want 422", changedDestination.StatusCode)
	}
	changedDestination.Body.Close()
	if _, err := os.Stat(filepath.Join(dir, "different-restore.db")); !os.IsNotExist(err) {
		t.Fatalf("changed destination was unexpectedly created: %v", err)
	}
	if err := session.VerifySQLite(filepath.Join(dir, "restored-upload.db")); err != nil {
		t.Fatalf("uploaded restored file invalid: %v", err)
	}
	// Existing destinations remain byte-for-byte unchanged on binary upload.
	if err := os.WriteFile(existingPath, []byte("preserve this file"), 0o600); err != nil {
		t.Fatal(err)
	}
	conflict := postUpload("existing.db", true, backup, "restore-upload-existing")
	if conflict.StatusCode != http.StatusConflict {
		body, _ := io.ReadAll(conflict.Body)
		conflict.Body.Close()
		t.Fatalf("binary restore to existing destination = %d: %s", conflict.StatusCode, body)
	}
	conflict.Body.Close()
	if contents, err := os.ReadFile(existingPath); err != nil || string(contents) != "preserve this file" {
		t.Fatalf("binary restore changed existing destination = %q, err = %v", contents, err)
	}
	invalidUpload := postUpload("invalid-upload.db", true, []byte("not sqlite"), "restore-upload-invalid")
	if invalidUpload.StatusCode != http.StatusUnprocessableEntity {
		invalidUpload.Body.Close()
		t.Fatalf("invalid binary restore = %d, want 422", invalidUpload.StatusCode)
	}
	invalidUpload.Body.Close()
	if _, err := os.Stat(filepath.Join(dir, "invalid-upload.db")); !os.IsNotExist(err) {
		t.Fatalf("invalid backup destination exists: %v", err)
	}
	unconfirmed := postUpload("unconfirmed.db", false, backup, "restore-upload-unconfirmed")
	if unconfirmed.StatusCode != http.StatusBadRequest {
		unconfirmed.Body.Close()
		t.Fatalf("binary restore without confirmation = %d, want 400", unconfirmed.StatusCode)
	}
	unconfirmed.Body.Close()
	escaping := postUpload("../escape.db", true, backup, "restore-upload-escape")
	if escaping.StatusCode != http.StatusBadRequest {
		escaping.Body.Close()
		t.Fatalf("binary restore outside workspace = %d, want 400", escaping.StatusCode)
	}
	escaping.Body.Close()
	outsideDir := t.TempDir()
	linkedDir := filepath.Join(dir, "outside-link")
	if err := os.Symlink(outsideDir, linkedDir); err != nil {
		t.Logf("symlink boundary case not available on this host: %v", err)
	} else {
		symlinkEscape := postUpload(filepath.Join("outside-link", "escape.db"), true, backup, "restore-upload-symlink-escape")
		if symlinkEscape.StatusCode != http.StatusBadRequest {
			symlinkEscape.Body.Close()
			t.Fatalf("binary restore through external symlink = %d, want 400", symlinkEscape.StatusCode)
		}
		symlinkEscape.Body.Close()
		if _, err := os.Stat(filepath.Join(outsideDir, "escape.db")); !os.IsNotExist(err) {
			t.Fatalf("binary restore wrote through external symlink: %v", err)
		}
	}
	liveOverwrite := postUpload("live.db", true, backup, "restore-upload-live")
	if liveOverwrite.StatusCode != http.StatusBadRequest {
		liveOverwrite.Body.Close()
		t.Fatalf("binary restore to active database = %d, want 400", liveOverwrite.StatusCode)
	}
	liveOverwrite.Body.Close()
	largeRequest := httptest.NewRequest(http.MethodPost, ts.URL+"/api/v1/restore?confirm=true&dest=too-large.db", bytes.NewReader([]byte("small")))
	largeRequest.ContentLength = maxBackupUploadBytes + 1
	largeRequest.Header.Set("Content-Type", "application/vnd.sqlite3")
	largeRequest.Header.Set("Idempotency-Key", "restore-upload-too-large")
	largeResponse := httptest.NewRecorder()
	s.handler().ServeHTTP(largeResponse, largeRequest)
	if largeResponse.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize binary restore = %d, want 413: %s", largeResponse.Code, largeResponse.Body.String())
	}
	if leftovers, err := filepath.Glob(filepath.Join(dir, ".createcode-restore-*.tmp")); err != nil || len(leftovers) != 0 {
		t.Fatalf("binary restore temporary files = %v, err = %v", leftovers, err)
	}

	restored, err := session.Open(filepath.Join(dir, "restored.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	gotSessions, gotMessages, err := restored.Counts(ctx)
	if err != nil || gotSessions != wantSessions || gotMessages != wantMessages {
		t.Fatalf("restored counts = %d/%d, want %d/%d, err = %v", gotSessions, gotMessages, wantSessions, wantMessages, err)
	}
	gotSession, err := restored.GetSession(ctx, sessionID)
	if err != nil || gotSession.Title != "restore fixture" || gotSession.CWD != "/workspace" {
		t.Fatalf("restored session = %+v, err = %v", gotSession, err)
	}
	association, found, err := restored.GetProjectAssociation(ctx, sessionID)
	if err != nil || !found || association != "/projects/restore" {
		t.Fatalf("restored association = %q, %t, err = %v", association, found, err)
	}
	comments, err := restored.ListDiffComments(ctx, sessionID, "")
	if err != nil || len(comments) != 1 || comments[0].Body != "keep comment" {
		t.Fatalf("restored comments = %+v, err = %v", comments, err)
	}
	// Refuses to overwrite the live DB.
	if r := post(`{"path":"backup.db","dest":"live.db","confirm":true}`); r.StatusCode != http.StatusBadRequest {
		t.Fatalf("live overwrite = %d, want 400", r.StatusCode)
	}
	// Refuses a dest that escapes the workspace.
	if r := post(`{"path":"backup.db","dest":"../escape.db","confirm":true}`); r.StatusCode != http.StatusBadRequest {
		t.Fatalf("escaping dest = %d, want 400", r.StatusCode)
	}
	// Refuses absolute paths (must be workspace-relative).
	if r := post(`{"path":` + jsonString(filepath.Join(dir, "backup.db")) + `,"dest":"restored.db","confirm":true}`); r.StatusCode != http.StatusBadRequest {
		t.Fatalf("absolute path = %d, want 400", r.StatusCode)
	}

	// Starting a fresh server with the alternate database path must expose the
	// restored session through the normal API. The live database remains open
	// and is never replaced by this offline restore flow.
	restoredDB := filepath.Join(dir, "restored-upload.db")
	t.Setenv("CREATECODE_DB", restoredDB)
	configuredDB, err := session.DefaultPath()
	if err != nil || configuredDB != restoredDB {
		t.Fatalf("configured database path = %q, want %q (err %v)", configuredDB, restoredDB, err)
	}
	restoredServer := newTestServerAt(t, configuredDB, 2, time.Second)
	restoredHTTP := httptest.NewServer(restoredServer.handler())
	defer restoredHTTP.Close()
	listResp, err := http.Get(restoredHTTP.URL + "/api/v1/sessions")
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Items []session.Session `json:"items"`
	}
	decodeErr := json.NewDecoder(listResp.Body).Decode(&page)
	listResp.Body.Close()
	if decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("reopened sessions status = %d, want 200", listResp.StatusCode)
	}
	found = false
	for _, got := range page.Items {
		if got.ID == sessionID && got.Title == "restore fixture" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("reopened server sessions = %+v, missing restored session %q", page.Items, sessionID)
	}
}
