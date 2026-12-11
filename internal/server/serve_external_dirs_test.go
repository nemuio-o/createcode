package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestExternalDirectoriesEndpoint(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(root, "config"))
	allowed := filepath.Join(root, "shared docs")
	if err := os.MkdirAll(allowed, 0o755); err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t, 2, time.Second)
	s.token = "root-token"
	if err := s.st.SeedAPIToken(context.Background(), "api-admin", "read write admin", hashToken("admin-token")); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	do := func(method, token, body string) (int, map[string]any) {
		req, _ := http.NewRequest(method, ts.URL+"/api/v1/settings/external-directories", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Idempotency-Key", "k-"+method+token+body)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	if code, _ := do(http.MethodGet, "admin-token", ""); code != http.StatusForbidden {
		t.Fatalf("API token with admin scope GET = %d, want 403", code)
	}
	if code, _ := do(http.MethodPut, "admin-token", `{"directories":[]}`); code != http.StatusForbidden {
		t.Fatalf("API token with admin scope PUT = %d, want 403", code)
	}
	body, _ := json.Marshal(map[string]any{"directories": []string{allowed}})
	code, out := do(http.MethodPut, "root-token", string(body))
	if code != http.StatusOK {
		t.Fatalf("operator PUT = %d %v", code, out)
	}
	if got := out["user"]; !reflect.DeepEqual(got, []any{allowed}) {
		t.Fatalf("saved list = %#v", got)
	}
	code, out = do(http.MethodGet, "root-token", "")
	if code != http.StatusOK || !reflect.DeepEqual(out["user"], []any{allowed}) {
		t.Fatalf("operator GET = %d %v", code, out)
	}
	bad, _ := json.Marshal(map[string]any{"directories": []string{filepath.Join(root, "missing")}})
	if code, _ := do(http.MethodPut, "root-token", string(bad)); code != http.StatusUnprocessableEntity {
		t.Fatalf("missing folder = %d, want 422", code)
	}
	if code, out = do(http.MethodGet, "root-token", ""); !reflect.DeepEqual(out["user"], []any{allowed}) {
		t.Fatalf("a refused PUT changed the list: %v", out)
	}
}
