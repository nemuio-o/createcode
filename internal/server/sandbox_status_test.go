package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/sandboxmode"
)

func TestSandboxStatusEndpoint(t *testing.T) {
	t.Setenv("CREATECODE_APPROVAL_MODE", "")
	t.Setenv("CREATECODE_SANDBOX", "")
	t.Setenv("CREATECODE_SANDBOX_CONFIG", filepath.Join(t.TempDir(), "sandbox.json"))
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	dir := t.TempDir()
	endpoint := ts.URL + "/api/v1/sandbox/status?cwd=" + url.QueryEscape(dir)

	get := func() (int, sandboxmode.Status) {
		t.Helper()
		resp, err := http.Get(endpoint)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var status sandboxmode.Status
		if resp.StatusCode == http.StatusOK {
			if err := json.NewDecoder(resp.Body).Decode(&status); err != nil {
				t.Fatal(err)
			}
		}
		return resp.StatusCode, status
	}

	code, status := get()
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	if status.Platform != runtime.GOOS {
		t.Fatalf("platform = %q, want %q", status.Platform, runtime.GOOS)
	}
	if status.Mode != "sandbox" {
		t.Fatalf("default mode = %q, want sandbox", status.Mode)
	}

	t.Setenv("CREATECODE_APPROVAL_MODE", "ask")
	if _, status := get(); status.Mode != "ask" {
		t.Fatalf("mode = %q, want ask", status.Mode)
	}

	t.Setenv("CREATECODE_APPROVAL_MODE", "")
	t.Setenv("CREATECODE_SANDBOX", "off")
	_, status = get()
	if status.ShellSandboxed {
		t.Fatal("shellSandboxed is true with CREATECODE_SANDBOX=off")
	}
	wantReason := "unsupported_os"
	if runtime.GOOS == "windows" {
		wantReason = "disabled"
	}
	if status.Reason != wantReason {
		t.Fatalf("reason = %q, want %q", status.Reason, wantReason)
	}

	bad := ts.URL + "/api/v1/sandbox/status?cwd=" + url.QueryEscape(filepath.Join(dir, "missing"))
	resp, err := http.Get(bad)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing cwd = %d, want 400", resp.StatusCode)
	}
}
