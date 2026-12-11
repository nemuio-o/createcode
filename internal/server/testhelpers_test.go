package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/session"
)

type fakeProvider struct {
	mu       sync.Mutex
	baseURL  string
	requests []provider.ChatRequest
	respond  func(n int, req provider.ChatRequest) provider.ChatResponse
}

func startFakeProvider(t *testing.T, respond func(n int, req provider.ChatRequest) provider.ChatResponse) *fakeProvider {
	t.Helper()
	fp := &fakeProvider{respond: respond}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req provider.ChatRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		fp.mu.Lock()
		n := len(fp.requests)
		fp.requests = append(fp.requests, req)
		fp.mu.Unlock()
		resp := fp.respond(n, req)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	fp.baseURL = srv.URL
	t.Cleanup(srv.Close)
	return fp
}

func (f *fakeProvider) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

func (f *fakeProvider) first() provider.ChatRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests[0]
}

func (f *fakeProvider) last() provider.ChatRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests[len(f.requests)-1]
}

func chatText(s string) provider.ChatResponse {
	return provider.ChatResponse{
		Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant, Content: s}}},
		Usage:   provider.Usage{PromptTokens: 5, CompletionTokens: 2, TotalTokens: 7},
	}
}

func fileExistsCommand(name string) string {
	if runtime.GOOS == "windows" {
		return "if exist " + name + " (exit 0) else (exit 1)"
	}
	return "test -f " + name
}

func fileContentCommand(name, content string) string {
	if runtime.GOOS == "windows" {
		return "findstr " + content + " " + name + " >nul"
	}
	return "test \"$(cat " + name + ")\" = \"" + content + "\""
}

func setRunEnv(t *testing.T, baseURL, dir string) string {
	t.Helper()
	db := filepath.Join(dir, "cc.db")
	t.Setenv("CREATECODE_BASE_URL", baseURL)
	t.Setenv("CREATECODE_API_KEY", "test-key")
	t.Setenv("CREATECODE_DB", db)
	t.Setenv("CREATECODE_VERIFY", "")
	return db
}

func isolateLogs(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audit", "approvals.log")
	t.Setenv("CREATECODE_APPROVAL_LOG", path)
	return path
}

func writeHousekeepJSON(t *testing.T, path string, value any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	done := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	func() {
		defer func() {
			os.Stdout = old
			_ = w.Close()
		}()
		fn()
	}()
	return <-done
}

func captureRunStderr(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	defer func() { os.Stderr = old }()
	fn()
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Close()
	return string(data)
}

func findAuditEvent(t *testing.T, events []session.EventRow) auditEvent {
	t.Helper()
	for _, event := range events {
		if event.Type != "audit" {
			continue
		}
		var got auditEvent
		if err := json.Unmarshal([]byte(event.Payload), &got); err != nil {
			t.Fatalf("audit event payload = %q: %v", event.Payload, err)
		}
		return got
	}
	t.Fatalf("no audit event in %+v", events)
	return auditEvent{}
}

func isolateHomeDir(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "appdata"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "localappdata"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	return home
}

// ensureIsolatedProfile keeps a profile that a launcher already isolated under
// the temp directory (the ui-e2e scripts assert on that exact home), and
// otherwise switches to a fresh one so a test never touches the real profile.
func ensureIsolatedProfile(t *testing.T) {
	t.Helper()
	tmp, err := filepath.Abs(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inside := func(name string) bool {
		value := os.Getenv(name)
		if value == "" {
			return runtime.GOOS != "windows" || (name != "USERPROFILE" && name != "APPDATA" && name != "LOCALAPPDATA")
		}
		abs, err := filepath.Abs(value)
		if err != nil {
			return false
		}
		rel, err := filepath.Rel(tmp, abs)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
	}
	for _, name := range []string{"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME"} {
		if !inside(name) {
			isolateHomeDir(t)
			return
		}
	}
}

func writeServeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
