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
)

func TestFSOperationsCreateAndRenameWithoutReplacing(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	parent := t.TempDir()
	root := filepath.Join(parent, "workspace")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	handler := s.handler()
	request := func(action, path, newPath string) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(fsOperationRequest{Action: action, Path: path, NewPath: newPath})
		if err != nil {
			t.Fatal(err)
		}
		query := "cwd=" + url.QueryEscape(root)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/fs/operations?"+query, strings.NewReader(string(body)))
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response
	}

	if response := request("create-folder", "notes", ""); response.Code != http.StatusOK {
		t.Fatalf("create folder status=%d body=%s", response.Code, response.Body)
	}
	if info, err := os.Stat(filepath.Join(root, "notes")); err != nil || !info.IsDir() {
		t.Fatalf("created folder info=%v err=%v", info, err)
	}
	if response := request("create-folder", "notes", ""); response.Code != http.StatusConflict {
		t.Fatalf("duplicate folder status=%d body=%s, want 409", response.Code, response.Body)
	}

	if response := request("create-file", filepath.Join("notes", "draft.txt"), ""); response.Code != http.StatusOK {
		t.Fatalf("create file status=%d body=%s", response.Code, response.Body)
	}
	file := filepath.Join(root, "notes", "draft.txt")
	if data, err := os.ReadFile(file); err != nil || len(data) != 0 {
		t.Fatalf("created file content=%q err=%v", data, err)
	}
	if err := os.WriteFile(file, []byte("keep this"), 0o600); err != nil {
		t.Fatal(err)
	}
	if response := request("create-file", filepath.Join("notes", "draft.txt"), ""); response.Code != http.StatusConflict {
		t.Fatalf("duplicate file status=%d body=%s, want 409", response.Code, response.Body)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "keep this" {
		t.Fatalf("duplicate create changed file content=%q err=%v", data, err)
	}

	if response := request("rename-file", filepath.Join("notes", "draft.txt"), filepath.Join("notes", "final.txt")); response.Code != http.StatusOK {
		t.Fatalf("rename status=%d body=%s", response.Code, response.Body)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("source still exists after rename: err=%v", err)
	}
	renamed := filepath.Join(root, "notes", "final.txt")
	if data, err := os.ReadFile(renamed); err != nil || string(data) != "keep this" {
		t.Fatalf("renamed file content=%q err=%v", data, err)
	}
	if response := request("rename-file", filepath.Join("notes", "draft.txt"), filepath.Join("notes", "final.txt")); response.Code != http.StatusNotFound {
		t.Fatalf("repeated rename status=%d body=%s, want 404", response.Code, response.Body)
	}

	existing := filepath.Join(root, "notes", "preserved.txt")
	if err := os.WriteFile(existing, []byte("do not replace"), 0o600); err != nil {
		t.Fatal(err)
	}
	if response := request("rename-file", filepath.Join("notes", "final.txt"), filepath.Join("notes", "preserved.txt")); response.Code != http.StatusConflict {
		t.Fatalf("rename to existing path status=%d body=%s, want 409", response.Code, response.Body)
	}
	if data, err := os.ReadFile(existing); err != nil || string(data) != "do not replace" {
		t.Fatalf("destination content=%q err=%v", data, err)
	}
	if data, err := os.ReadFile(renamed); err != nil || string(data) != "keep this" {
		t.Fatalf("source content after rejected rename=%q err=%v", data, err)
	}

	outside := filepath.Join(parent, "outside-fs-operation.txt")
	if response := request("create-file", filepath.Join("..", filepath.Base(outside)), ""); response.Code != http.StatusBadRequest {
		t.Fatalf("traversal create status=%d body=%s, want 400", response.Code, response.Body)
	}
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Fatalf("traversal created outside file: err=%v", err)
	}
	if response := request("create-folder", filepath.Join(".git", "hooks"), ""); response.Code != http.StatusBadRequest {
		t.Fatalf("protected create status=%d body=%s, want 400", response.Code, response.Body)
	}
	if err := os.Symlink(parent, filepath.Join(root, "linked")); err == nil {
		if response := request("create-file", filepath.Join("linked", "escape.txt"), ""); response.Code != http.StatusBadRequest {
			t.Fatalf("symlink-parent create status=%d body=%s, want 400", response.Code, response.Body)
		}
		if _, err := os.Stat(filepath.Join(parent, "escape.txt")); !os.IsNotExist(err) {
			t.Fatalf("symlink-parent created outside file: err=%v", err)
		}
	}
	if response := request("copy", "notes/copy.txt", ""); response.Code != http.StatusBadRequest {
		t.Fatalf("unsupported operation status=%d body=%s, want 400", response.Code, response.Body)
	}
}

func TestFSOperationsRequireTemporaryWorkspaceSessionAndOwner(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "server-admin-token"
	s.tempWorkspaceRoot = filepath.Join(t.TempDir(), "workspaces")
	for _, subject := range []string{"owner", "other"} {
		if err := s.st.SeedAPIToken(t.Context(), subject, "read write admin", hashToken(subject+"-token")); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	post := func(token, path string, body []byte) (int, string) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader(string(body)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		if path == "/api/v1/sessions" {
			req.Header.Set("Idempotency-Key", "fs-operation-auth:create-session")
		}
		response, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return response.StatusCode, string(data)
	}

	createSession := []byte(`{"title":"private fs operations","model":"model","workspaceType":"temporary"}`)
	status, response := post("owner-token", "/api/v1/sessions", createSession)
	if status != http.StatusCreated {
		t.Fatalf("temporary session create status=%d body=%s, want 201", status, response)
	}
	var session struct {
		ID  string `json:"id"`
		CWD string `json:"cwd"`
	}
	if err := json.Unmarshal([]byte(response), &session); err != nil {
		t.Fatal(err)
	}
	if session.ID == "" || session.CWD == "" {
		t.Fatalf("temporary session response lacks identity: %+v", session)
	}
	postOperation := func(token, sessionID, name string) (int, string) {
		t.Helper()
		body, err := json.Marshal(fsOperationRequest{Action: "create-file", Path: name})
		if err != nil {
			t.Fatal(err)
		}
		query := url.Values{"cwd": {session.CWD}, "sessionID": {sessionID}}
		return post(token, "/api/v1/fs/operations?"+query.Encode(), body)
	}

	if status, body := postOperation("owner-token", "", "missing-session.txt"); status != http.StatusConflict {
		t.Fatalf("missing temporary session status=%d body=%s, want 409", status, body)
	}
	if status, body := postOperation("owner-token", "another-session", "wrong-session.txt"); status != http.StatusConflict {
		t.Fatalf("wrong temporary session status=%d body=%s, want 409", status, body)
	}
	if status, body := postOperation("other-token", session.ID, "foreign-owner.txt"); status != http.StatusForbidden {
		t.Fatalf("foreign owner status=%d body=%s, want 403", status, body)
	}
	for _, name := range []string{"missing-session.txt", "wrong-session.txt", "foreign-owner.txt"} {
		if _, err := os.Stat(filepath.Join(session.CWD, name)); !os.IsNotExist(err) {
			t.Fatalf("rejected request created %q: stat err=%v", name, err)
		}
	}
	if status, body := postOperation("owner-token", session.ID, "owner-only.txt"); status != http.StatusOK {
		t.Fatalf("owner create status=%d body=%s, want 200", status, body)
	}
}
