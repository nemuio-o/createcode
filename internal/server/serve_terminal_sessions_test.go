package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/terminal"
)

func TestTerminalInputStatusReadsDurableIdempotencyState(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	key := "operation-123"
	path := "/api/v1/terminals/term_example/input"
	scope := "POST " + path + "|" + hashToken(s.token) + "|" + hashIdempotencyIdentity("anon")
	if _, err := s.ledger.IdemClaim(context.Background(), scope, key, "request-hash", time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		state  string
		status int
	}{
		{name: "in progress", state: "in-progress", status: http.StatusOK},
		{name: "response stored", state: "response-stored", status: http.StatusOK},
		{name: "missing record", state: "unknown", status: http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "response stored" {
				if err := s.ledger.IdemComplete(context.Background(), scope, key, http.StatusOK, `{"accepted":true}`); err != nil {
					t.Fatal(err)
				}
			}
			if tc.name == "missing record" {
				if err := s.ledger.IdemDelete(context.Background(), scope, key); err != nil {
					t.Fatal(err)
				}
			}
			req := httptest.NewRequest(http.MethodGet, path+"-status/"+key, nil)
			req.SetPathValue("id", "term_example")
			req.SetPathValue("key", key)
			res := httptest.NewRecorder()
			s.handleTerminalInputStatus(res, req)
			if res.Code != tc.status || !strings.Contains(res.Body.String(), `"state":"`+tc.state+`"`) {
				t.Fatalf("status = %d body=%s, want state %q", res.Code, res.Body.String(), tc.state)
			}
		})
	}
}

func TestTemporarySessionCannotCreateShellInAnotherSessionsWorkspace(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	root := filepath.Join(t.TempDir(), "managed")
	first, err := s.st.CreateTemporarySession(t.Context(), "terminal-owner-a", "request-a", root, "first", "model", "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.st.CreateTemporarySession(t.Context(), "terminal-owner-b", "request-b", root, "second", "model", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(first.CWD, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(second.CWD, 0700); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{"cwd": first.CWD, "sessionID": second.ID, "cols": 100, "rows": 30})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/terminals", strings.NewReader(string(body)))
	req.Header.Set("Idempotency-Key", "cross-session-shell")
	rec := httptest.NewRecorder()
	s.handleTerminals(rec, req)
	if rec.Code != http.StatusConflict {
		var created terminal.Terminal
		if err := json.Unmarshal(rec.Body.Bytes(), &created); err == nil && created.ID != "" {
			_ = s.terminals.Stop(created.ID)
		}
		t.Fatalf("cross-session shell workspace status = %d, want 409: %s", rec.Code, rec.Body.String())
	}
}

func TestTemporaryWorkspaceSubdirectoryCannotCreateUnboundShell(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	root := filepath.Join(t.TempDir(), "managed")
	owner, err := s.st.CreateTemporarySession(t.Context(), "terminal-subdir-owner", "request-owner", root, "owner", "model", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(owner.CWD, "src"), 0700); err != nil {
		t.Fatal(err)
	}
	otherCWD := filepath.Join(t.TempDir(), "ordinary")
	other, err := s.st.CreateSession(t.Context(), "other", otherCWD, "model")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		cwd       string
		sessionID string
	}{
		{name: "other session at root", cwd: owner.CWD, sessionID: other},
		{name: "missing session at root", cwd: owner.CWD},
		{name: "different session in subdirectory", cwd: filepath.Join(owner.CWD, "src"), sessionID: other},
		{name: "missing session in subdirectory", cwd: filepath.Join(owner.CWD, "src")},
		{name: "owner cannot widen to subdirectory", cwd: filepath.Join(owner.CWD, "src"), sessionID: owner.ID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body, err := json.Marshal(map[string]any{"cwd": tc.cwd, "sessionID": tc.sessionID, "cols": 100, "rows": 30})
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "/api/v1/terminals", strings.NewReader(string(body)))
			req.Header.Set("Idempotency-Key", "terminal-subdir-"+tc.name)
			rec := httptest.NewRecorder()
			s.handleTerminals(rec, req)
			if rec.Code != http.StatusConflict {
				var created terminal.Terminal
				if err := json.Unmarshal(rec.Body.Bytes(), &created); err == nil && created.ID != "" {
					_ = s.terminals.Stop(created.ID)
				}
				t.Fatalf("shell creation in another session's temporary subdirectory = %d, want 409: %s", rec.Code, rec.Body.String())
			}
		})
	}
	// The boundary cases above assert 409 and run everywhere. The positive case
	// below needs a real shell, and creating one requires Windows ConPTY.
	if runtime.GOOS != "windows" {
		return
	}
	body, err := json.Marshal(map[string]any{"cwd": owner.CWD, "sessionID": owner.ID, "cols": 100, "rows": 30})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/terminals", strings.NewReader(string(body)))
	req.Header.Set("Idempotency-Key", "terminal-subdir-owner-root")

	rec := httptest.NewRecorder()
	s.handleTerminals(rec, req)
	if runtime.GOOS != "windows" {
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "requires Windows ConPTY") {
			t.Fatalf("owner shell at assigned root = %d: %s; want explicit unsupported-platform response", rec.Code, rec.Body.String())
		}
		return
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("owner shell at assigned root = %d, want 201: %s", rec.Code, rec.Body.String())
	}
	var created terminal.Terminal
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	_ = s.terminals.Stop(created.ID)
}

func TestExpiredTerminalInputStatusReturnsUnknown(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	key := "expired-operation"
	path := "/api/v1/terminals/term_example/input"
	scope := "POST " + path + "|" + hashToken(s.token) + "|" + hashIdempotencyIdentity("anon")
	if _, err := s.ledger.IdemClaim(context.Background(), scope, key, "request-hash", time.Now().Add(-25*time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, path+"-status/"+key, nil)
	req.SetPathValue("id", "term_example")
	req.SetPathValue("key", key)
	res := httptest.NewRecorder()
	s.handleTerminalInputStatus(res, req)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"state":"unknown"`) {
		t.Fatalf("expired status = %d %s", res.Code, res.Body.String())
	}
}

func TestTerminalInputFailsClosedWithoutIdempotencyLedger(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.ledger = nil
	req := httptest.NewRequest(http.MethodPost, "/api/v1/terminals/term_example/input", strings.NewReader(`{"text":"echo unsafe retry"}`))
	req.Header.Set("Idempotency-Key", "operation-123")
	req.SetPathValue("id", "term_example")
	res := httptest.NewRecorder()
	s.handleTerminalInput(res, req)
	if res.Code != http.StatusNotImplemented {
		t.Fatalf("input status = %d, want 501", res.Code)
	}
}

func TestTerminalPartialWriteIsReturnedAsUnknownDelivery(t *testing.T) {
	rec := httptest.NewRecorder()
	terminalProblem(rec, terminal.ErrInputOutcomeUnknown)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("partial write status = %d, want 503", rec.Code)
	}
}

func TestTerminalInputReplayDoesNotWriteTwice(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows ConPTY lifecycle")
	}
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	terminal, err := s.terminals.Create(t.Context(), dir, "", 100, 30)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "delivery-count.txt")
	command := "echo marker>>\"" + file + "\"\r"
	body, err := json.Marshal(map[string]string{"text": command})
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/terminals/" + terminal.ID + "/input"
	request := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "lost-shell-response")
		res := httptest.NewRecorder()
		s.handler().ServeHTTP(res, req)
		return res
	}
	first := request()
	if first.Code != http.StatusOK {
		t.Fatalf("first input status=%d body=%s", first.Code, first.Body.String())
	}
	second := request()
	if second.Code != http.StatusOK || second.Header().Get("Idempotent-Replay") != "true" {
		t.Fatalf("replayed input status=%d replay=%q body=%s", second.Code, second.Header().Get("Idempotent-Replay"), second.Body.String())
	}
	statusReq := httptest.NewRequest(http.MethodGet, path+"-status/lost-shell-response", nil)
	statusRes := httptest.NewRecorder()
	s.handler().ServeHTTP(statusRes, statusReq)
	if statusRes.Code != http.StatusOK || !strings.Contains(statusRes.Body.String(), `"state":"response-stored"`) {
		t.Fatalf("input status query = %d %s", statusRes.Code, statusRes.Body.String())
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		data, readErr := os.ReadFile(file)
		if readErr == nil {
			if strings.Count(string(data), "marker") != 1 {
				t.Fatalf("shell input executed more than once: %q", data)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("shell input side effect did not complete")
}

func TestTerminalSessionsHTTPLifecycle(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows ConPTY lifecycle")
	}
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	body, _ := json.Marshal(map[string]any{"cwd": dir, "cols": 100, "rows": 30})
	req := httptest.NewRequest("POST", "/api/v1/terminals", strings.NewReader(string(body)))
	req.Header.Set("Idempotency-Key", "create-terminal")
	rec := httptest.NewRecorder()
	s.handleTerminals(rec, req)
	if rec.Code != 201 {
		t.Fatalf("create %d %s", rec.Code, rec.Body.String())
	}
	var state terminal.Terminal
	if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest("GET", "/api/v1/terminals/"+state.ID, nil)
	req.SetPathValue("id", state.ID)
	rec = httptest.NewRecorder()
	s.handleTerminalSession(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), state.ID) {
		t.Fatalf("get terminal %d %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest("POST", "/api/v1/terminals/"+state.ID+"/resize", strings.NewReader(`{"cols":120,"rows":40}`))
	req.SetPathValue("id", state.ID)
	req.Header.Set("Idempotency-Key", "resize-terminal")
	rec = httptest.NewRecorder()
	s.handleTerminalResize(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"cols":120`) || !strings.Contains(rec.Body.String(), `"rows":40`) {
		t.Fatalf("resize terminal %d %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest("POST", "/api/v1/terminals/"+state.ID+"/input", strings.NewReader(`{"text":"echo HTTP_TERMINAL_CHECK\r"}`))
	req.SetPathValue("id", state.ID)
	req.Header.Set("Idempotency-Key", "input-terminal")
	rec = httptest.NewRecorder()
	s.handleTerminalInput(rec, req)
	if rec.Code != 200 {
		t.Fatalf("input %d %s", rec.Code, rec.Body.String())
	}
	deadline := time.Now().Add(5 * time.Second)
	seenOutput := false
	for time.Now().Before(deadline) {
		current, _ := s.terminals.Get(state.ID)
		if strings.Contains(current.Output, "HTTP_TERMINAL_CHECK") {
			seenOutput = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !seenOutput {
		t.Fatal("terminal command output not captured")
	}
	rec = httptest.NewRecorder()
	s.handleTerminals(rec, httptest.NewRequest("GET", "/api/v1/terminals", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), state.ID) {
		t.Fatal("terminal did not survive view reconnection")
	}
	req = httptest.NewRequest("DELETE", "/api/v1/terminals/"+state.ID, nil)
	req.SetPathValue("id", state.ID)
	rec = httptest.NewRecorder()
	s.handleTerminalSession(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"status":"stopped"`) {
		t.Fatalf("stop %d %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest("GET", "/api/v1/terminals/missing", nil)
	req.SetPathValue("id", "missing")
	rec = httptest.NewRecorder()
	s.handleTerminalSession(rec, req)
	if rec.Code != 404 {
		t.Fatalf("missing %d", rec.Code)
	}
}
