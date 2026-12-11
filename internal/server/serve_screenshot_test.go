package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestScreenshotEndpoint(t *testing.T) {
	t.Setenv("CREATECODE_SCREENSHOT_CMD", "echo {url} {out}")
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := postIdem(t, ts.URL+"/api/v1/screenshot", `{"url":"http://localhost:4321"}`)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("screenshot = %d, want 200", resp.StatusCode)
	}
	var out struct {
		IsError bool   `json:"isError"`
		Output  string `json:"output"`
		Out     string `json:"out"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.IsError || !strings.Contains(out.Output, "http://localhost:4321") || out.Out == "" {
		t.Fatalf("screenshot = %+v, err = %v", out, err)
	}
}

func TestScreenshotUnconfigured(t *testing.T) {
	t.Setenv("CREATECODE_SCREENSHOT_CMD", "")
	s := newTestServer(t, 2, time.Second)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/screenshot", strings.NewReader(`{"url":"u"}`))
	req.Header.Set("Idempotency-Key", "k")
	s.handleScreenshot(rec, req)
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("unconfigured = %d, want 501", rec.Code)
	}
}

// TestScreenshotInjectionIsLiteral proves a caller-supplied url cannot break out
// of the configured command and run a second command.
func TestScreenshotInjectionIsLiteral(t *testing.T) {
	t.Setenv("CREATECODE_SCREENSHOT_CMD", "echo {url}")
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	marker := filepath.Join(dir, "pwned.txt")
	payload := "http://x; touch " + marker
	if runtime.GOOS == "windows" {
		payload = "http://x & echo pwned > " + marker
	}
	body, _ := json.Marshal(map[string]any{"cwd": dir, "url": payload})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/screenshot", strings.NewReader(string(body)))
	req.Header.Set("Idempotency-Key", "k")
	s.handleScreenshot(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("injection executed: marker file was created")
	}
}
