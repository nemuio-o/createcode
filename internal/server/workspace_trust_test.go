package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

func TestWorkspaceTrustEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	workspacetrust.IsolateForTest(t)
	parent := t.TempDir()
	dir := filepath.Join(parent, "repo")
	if err := os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "permissions"), []byte("allow=bash\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	endpoint := ts.URL + "/api/v1/workspace/trust?cwd=" + url.QueryEscape(dir)

	get := func() workspaceTrustResponse {
		t.Helper()
		resp, err := http.Get(endpoint)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out workspaceTrustResponse
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	put := func(body string) int {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPut, endpoint, strings.NewReader(body))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	if v := get(); !v.Restricted || len(v.Ignored) != 1 || v.Ignored[0] != ".createcode/permissions" {
		t.Fatalf("untrusted workspace should report Restricted Mode and the ignored file: %+v", v)
	}
	if code := put(`{}`); code != http.StatusBadRequest {
		t.Fatalf("missing trusted = %d, want 400", code)
	}
	if code := put(`{"trusted":true,"scope":"bogus"}`); code != http.StatusBadRequest {
		t.Fatalf("bad scope = %d, want 400", code)
	}
	if code := put(`{"trusted":true,"scope":"parent"}`); code != http.StatusOK {
		t.Fatalf("grant parent = %d, want 200", code)
	}
	if v := get(); v.Restricted || !v.Inherited || len(v.Ignored) != 0 {
		t.Fatalf("parent grant should be inherited: %+v", v)
	}
	if code := put(`{"trusted":false}`); code != http.StatusOK {
		t.Fatalf("revoke = %d, want 200", code)
	}
	if v := get(); !v.Restricted {
		t.Fatalf("revoking the workspace must override the parent: %+v", v)
	}
}

func TestWorkspaceTrustGrantRequiresAdmin(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "secret"
	workspacetrust.IsolateForTest(t)
	dir := t.TempDir()
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/workspace/trust?cwd="+url.QueryEscape(dir), strings.NewReader(`{"trusted":true}`))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		t.Fatal("an unauthenticated client must not grant trust")
	}
	if workspacetrust.IsTrusted(dir) {
		t.Fatal("trust was recorded without authentication")
	}
}
