package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDiagnosticsEndpoint(t *testing.T) {
	isolateHomeDir(t)
	t.Chdir(t.TempDir())
	dummy := "sk-serve-dummy-secret-4321"
	t.Setenv("CREATECODE_API_KEY", dummy)

	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/diagnostics")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d: %s", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("content-type = %q", ct)
	}
	if strings.Contains(string(body), dummy) {
		t.Fatalf("diagnostics leaked the API key: %s", body)
	}
	var report struct {
		GeneratedAt string `json:"generatedAt"`
		Version     struct {
			Version string `json:"version"`
			Commit  string `json:"commit"`
			Date    string `json:"date"`
		} `json:"version"`
		Checks []struct {
			ID     string `json:"id"`
			Name   string `json:"name"`
			Status string `json:"status"`
			Detail string `json:"detail"`
			Remedy string `json:"remedy"`
		} `json:"checks"`
	}
	if err := json.Unmarshal(body, &report); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	if report.GeneratedAt == "" {
		t.Fatal("generatedAt is empty")
	}
	if len(report.Checks) == 0 {
		t.Fatal("no checks")
	}
	seen := map[string]bool{}
	for _, c := range report.Checks {
		if c.ID == "" || c.Name == "" {
			t.Fatalf("incomplete check: %+v", c)
		}
		switch c.Status {
		case "ok", "warn", "fail":
		default:
			t.Fatalf("check %q status = %q", c.ID, c.Status)
		}
		seen[c.ID] = true
	}
	for _, id := range []string{"config", "credentials", "workspace", "git", "go", "node", "provider", "disk", "logs", "port"} {
		if !seen[id] {
			t.Fatalf("missing check %q", id)
		}
	}
}

func TestDiagnosticsEndpointTextFormat(t *testing.T) {
	isolateHomeDir(t)
	t.Chdir(t.TempDir())
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/diagnostics?format=text")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d: %s", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("content-type = %q", ct)
	}
	text := string(body)
	if !strings.Contains(text, "createcode diagnostics") || !strings.Contains(text, "[ok] Workspace writability") {
		t.Fatalf("text report = %s", text)
	}
}

func TestDiagnosticsEndpointRequiresReadScope(t *testing.T) {
	isolateHomeDir(t)
	t.Chdir(t.TempDir())
	s := newTestServer(t, 2, time.Second)
	s.token = "root-token"
	if err := s.st.SeedAPIToken(context.Background(), "reader", "read", hashToken("read-token")); err != nil {
		t.Fatal(err)
	}
	if err := s.st.SeedAPIToken(context.Background(), "writer", "write", hashToken("write-token")); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	get := func(token string) *http.Response {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/diagnostics", nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	if r := get(""); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no token = %d, want 401", r.StatusCode)
	} else {
		r.Body.Close()
	}
	if r := get("read-token"); r.StatusCode != http.StatusOK {
		t.Fatalf("read token = %d, want 200", r.StatusCode)
	} else {
		r.Body.Close()
	}
	if r := get("root-token"); r.StatusCode != http.StatusOK {
		t.Fatalf("root token = %d, want 200", r.StatusCode)
	} else {
		r.Body.Close()
	}
	r := get("write-token")
	defer r.Body.Close()
	if r.StatusCode != http.StatusForbidden {
		t.Fatalf("write-only token = %d, want 403", r.StatusCode)
	}
	var problem map[string]any
	if err := json.NewDecoder(r.Body).Decode(&problem); err != nil {
		t.Fatal(err)
	}
	if problem["code"] != "insufficient_scope" {
		t.Fatalf("problem = %+v", problem)
	}
}

func TestDiagnosticCaptureGETAndPUT(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root-token"
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	request := func(method, body string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(method, ts.URL+"/api/v1/diagnostics/requests", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer root-token")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	initial := request(http.MethodGet, "")
	var state struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(initial.Body).Decode(&state); err != nil {
		t.Fatal(err)
	}
	initial.Body.Close()
	if state.Enabled {
		t.Fatal("request capture unexpectedly starts enabled")
	}

	updated := request(http.MethodPut, `{"enabled":true}`)
	if updated.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(updated.Body)
		updated.Body.Close()
		t.Fatalf("PUT diagnostics capture = %d %s", updated.StatusCode, body)
	}
	if err := json.NewDecoder(updated.Body).Decode(&state); err != nil {
		t.Fatal(err)
	}
	updated.Body.Close()
	if !state.Enabled {
		t.Fatal("PUT did not enable request capture")
	}

	verified := request(http.MethodGet, "")
	defer verified.Body.Close()
	if err := json.NewDecoder(verified.Body).Decode(&state); err != nil {
		t.Fatal(err)
	}
	if verified.StatusCode != http.StatusOK || !state.Enabled {
		t.Fatalf("GET after PUT = %d enabled=%t", verified.StatusCode, state.Enabled)
	}
}
