package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func isolateToolsConfig(t *testing.T) {
	t.Helper()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none"))
	t.Setenv("CREATECODE_SEARCH_PROVIDER", "")
	t.Setenv("SEARXNG_URL", "")
	t.Setenv("EXA_API_KEY", "")
	t.Setenv("TAVILY_API_KEY", "")
	t.Setenv("BRAVE_API_KEY", "")
}

func writeProjectTools(t *testing.T, dir, body string) {
	t.Helper()
	path := filepath.Join(dir, ".createcode", "tools.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestToolsListBuiltin(t *testing.T) {
	isolateToolsConfig(t)
	t.Chdir(t.TempDir())

	out := captureStdout(t, func() {
		if err := toolsCmd([]string{"list"}); err != nil {
			t.Fatalf("toolsCmd(list): %v", err)
		}
	})
	if !strings.Contains(out, "read\tbuiltin") {
		t.Fatalf("output = %q, want a builtin read entry", out)
	}
	if !strings.Contains(out, "plan_write\tbuiltin") {
		t.Fatalf("output = %q, want a builtin plan_write entry", out)
	}
	if strings.Contains(out, "websearch") {
		t.Fatalf("output = %q, want no websearch without a provider", out)
	}
}

func TestToolsListConfigured(t *testing.T) {
	isolateToolsConfig(t)
	dir := t.TempDir()
	t.Chdir(dir)
	writeProjectTools(t, dir, `{
  "version": 1,
  "tools": [{
    "name": "internal_lookup",
    "description": "Look up an internal record.",
    "parameters": {"type": "object", "properties": {"id": {"type": "string"}}},
    "method": "GET",
    "url": "https://api.example.com/lookup"
  }]
}`)

	out := captureStdout(t, func() {
		if err := toolsCmd([]string{"list"}); err != nil {
			t.Fatalf("toolsCmd(list): %v", err)
		}
	})
	if !strings.Contains(out, "internal_lookup\ttools.json") {
		t.Fatalf("output = %q, want internal_lookup from tools.json", out)
	}
}

func TestConfigValidateRejectsInvalid(t *testing.T) {
	const secret = "super-secret-value"
	cases := []struct {
		name string
		body string
		want string
	}{
		{
			name: "unknown provider type",
			body: `{
  "version": 1,
  "providers": {"broken": {"type": "unknownkind", "url": "https://search.example.com"}},
  "tools": [{"name": "lookup", "description": "d", "parameters": {"type": "object"}, "url": "https://api.example.com", "headers": {"Authorization": "Bearer ` + secret + `"}}]
}`,
			want: "unknown type",
		},
		{
			name: "missing url",
			body: `{
  "version": 1,
  "providers": {"broken": {"type": "searxng"}},
  "tools": [{"name": "lookup", "description": "d", "parameters": {"type": "object"}, "url": "https://api.example.com", "headers": {"Authorization": "Bearer ` + secret + `"}}]
}`,
			want: "url is required",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			isolateToolsConfig(t)
			dir := t.TempDir()
			t.Chdir(dir)
			writeProjectTools(t, dir, tc.body)

			var err error
			out := captureStdout(t, func() { err = configValidateCmd() })
			if err == nil {
				t.Fatal("configValidateCmd() = nil, want an error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tc.want)
			}
			if strings.Contains(err.Error(), secret) || strings.Contains(out, secret) {
				t.Fatalf("secret leaked: err=%q out=%q", err.Error(), out)
			}
		})
	}
}

func TestSearchTestNotConfigured(t *testing.T) {
	isolateToolsConfig(t)
	t.Chdir(t.TempDir())

	err := searchTestCmd([]string{"anything"})
	if err == nil {
		t.Fatal("searchTestCmd() = nil, want an error")
	}
	if !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("error = %q, want a not-configured message", err.Error())
	}
}

func TestSearchTestEnvSearxng(t *testing.T) {
	isolateToolsConfig(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"title":"Go Concurrency","url":"https://go.dev/blog","content":"Pipelines and cancellation"}]}`))
	}))
	defer srv.Close()
	t.Setenv("CREATECODE_SEARCH_PROVIDER", "searxng")
	t.Setenv("SEARXNG_URL", srv.URL)
	t.Chdir(t.TempDir())

	out := captureStdout(t, func() {
		if err := searchTestCmd([]string{"go", "concurrency"}); err != nil {
			t.Fatalf("searchTestCmd: %v", err)
		}
	})
	for _, want := range []string{"1. Go Concurrency — https://go.dev/blog", "  Pipelines and cancellation"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output = %q, want substring %q", out, want)
		}
	}
}
