package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// The configured server (settings) token may enter another API subject's
// temporary workspace, but only through the owning session and inside its
// root, and every such access is written to the audit log. API tokens keep
// their isolation even when they carry the admin scope.
func TestServerTokenMayEnterOtherSubjectsTemporaryWorkspace(t *testing.T) {
	var mu sync.Mutex
	var lines []string
	previous := adminAccessLog
	adminAccessLog = func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		lines = append(lines, fmt.Sprintf(format, args...))
	}
	t.Cleanup(func() { adminAccessLog = previous })
	takeLines := func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := lines
		lines = nil
		return out
	}

	s := newTestServer(t, 2, time.Second)
	s.token = "server-settings-token"
	for subject, scopes := range map[string]string{
		"owner":     "read write approve",
		"other":     "read write approve",
		"api-admin": "read write approve admin",
	} {
		if err := s.st.SeedAPIToken(t.Context(), subject, scopes, hashToken(subject+"-token")); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	request := func(method, path, token, requestID string, body []byte) (int, string) {
		t.Helper()
		req, err := http.NewRequest(method, ts.URL+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if requestID != "" {
			req.Header.Set("X-Request-Id", requestID)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", fmt.Sprintf("operator-%d", time.Now().UnixNano()))
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(data)
	}

	status, body := request(http.MethodPost, "/api/v1/sessions", "owner-token", "", []byte(`{"title":"owner","model":"model","workspaceType":"temporary"}`))
	if status != http.StatusCreated {
		t.Fatalf("temporary session creation = %d: %s", status, body)
	}
	var owner struct{ ID, CWD string }
	if err := json.Unmarshal([]byte(body), &owner); err != nil {
		t.Fatal(err)
	}
	takeLines()

	sessionPath := "/api/v1/sessions/" + url.PathEscape(owner.ID)
	workspace := "/api/v1/setup?" + url.Values{"cwd": {owner.CWD}, "sessionID": {owner.ID}}.Encode()

	// The server token reads the session and uses the workspace through the
	// owning session.
	if status, body := request(http.MethodGet, sessionPath, "server-settings-token", "operator-read", nil); status != http.StatusOK {
		t.Errorf("server token session read = %d: %s", status, body)
	}
	if status, body := request(http.MethodGet, workspace, "server-settings-token", "operator-workspace", nil); status != http.StatusOK {
		t.Errorf("server token workspace use = %d: %s", status, body)
	}
	audit := takeLines()
	for _, requestID := range []string{"operator-read", "operator-workspace"} {
		count := 0
		for _, line := range audit {
			if strings.Contains(line, "requestId="+requestID) {
				count++
				for _, want := range []string{`subject="admin"`, `owner="owner"`, fmt.Sprintf("session=%q", owner.ID)} {
					if !strings.Contains(line, want) {
						t.Errorf("audit line %q lacks %s", line, want)
					}
				}
			}
		}
		if count != 1 {
			t.Errorf("request %s wrote %d audit lines, want exactly 1: %q", requestID, count, audit)
		}
	}

	// The session binding still holds for the server token: no session, or a
	// session that does not own the workspace, is a conflict.
	for _, sessionID := range []string{"", "missing-session"} {
		query := url.Values{"cwd": {owner.CWD}}
		if sessionID != "" {
			query.Set("sessionID", sessionID)
		}
		if status, body := request(http.MethodGet, "/api/v1/setup?"+query.Encode(), "server-settings-token", "", nil); status != http.StatusConflict {
			t.Errorf("server token workspace without owning session %q = %d: %s, want 409", sessionID, status, body)
		}
	}

	// Other API subjects stay out, including one that carries the admin scope,
	// and nothing is written to the audit log for them.
	for _, token := range []string{"other-token", "api-admin-token"} {
		if status, body := request(http.MethodGet, sessionPath, token, "", nil); status != http.StatusNotFound {
			t.Errorf("%s session read = %d: %s, want 404", token, status, body)
		}
		if status, body := request(http.MethodGet, workspace, token, "", nil); status != http.StatusForbidden {
			t.Errorf("%s workspace use = %d: %s, want 403", token, status, body)
		}
	}
	if audit := takeLines(); len(audit) != 0 {
		t.Errorf("denied requests wrote audit lines: %q", audit)
	}

	// The owner's own access is not cross-access and is not audited.
	if status, body := request(http.MethodGet, sessionPath, "owner-token", "", nil); status != http.StatusOK {
		t.Errorf("owner session read = %d: %s", status, body)
	}
	if audit := takeLines(); len(audit) != 0 {
		t.Errorf("owner access wrote audit lines: %q", audit)
	}
}
