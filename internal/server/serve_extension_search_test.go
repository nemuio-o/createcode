package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/mcp"
	"github.com/nemuio-o/createcode/internal/plugin"
)

func TestExtensionSearchRoutes(t *testing.T) {
	isolateMCPManageEnv(t)
	outside := 0
	stand := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		outside++
		switch {
		case strings.HasPrefix(r.URL.Path, "/search/"):
			_, _ = w.Write([]byte(`{"items":[{"full_name":"o/r","description":"d","stargazers_count":3}]}`))
		case strings.HasPrefix(r.URL.Path, "/repos/"):
			_, _ = w.Write([]byte(`{"tree":[{"path":"skills/pdf/SKILL.md","type":"blob"}]}`))
		case r.URL.Path == "/v0.1/servers":
			_, _ = w.Write([]byte(`{"servers":[{"server":{"name":"com.routes/mcp","remotes":[{"type":"streamable-http","url":"https://routes.example/mcp"}]}}]}`))
		case r.URL.Path == "/o/r/HEAD/README.md":
			_, _ = w.Write([]byte("`claude mcp add demo -- npx demo-mcp`"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer stand.Close()
	oldAPI, oldRaw, oldRegistry := plugin.SourceAPIBaseURL, plugin.SourceRawBaseURL, mcp.RegistryBaseURL
	plugin.SourceAPIBaseURL, plugin.SourceRawBaseURL, mcp.RegistryBaseURL = stand.URL, stand.URL, stand.URL
	t.Cleanup(func() {
		plugin.SourceAPIBaseURL, plugin.SourceRawBaseURL, mcp.RegistryBaseURL = oldAPI, oldRaw, oldRegistry
	})
	s := newTestServer(t, 2, time.Second)
	get := func(path, scopes string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req = providerAdminCtx(req, scopes, "127.0.0.1:12345")
		rec := httptest.NewRecorder()
		switch {
		case strings.HasPrefix(path, "/api/v1/mcp-registry"):
			s.handleMCPRegistry(rec, req)
		case strings.HasPrefix(path, "/api/v1/plugins/github?"):
			s.handlePluginGitHubSearch(rec, req)
		case strings.HasPrefix(path, "/api/v1/mcp-github/"):
			req.SetPathValue("owner", "o")
			req.SetPathValue("repo", "r")
			s.handleMCPGitHubRepo(rec, req)
		default:
			req.SetPathValue("owner", "o")
			req.SetPathValue("repo", "r")
			s.handlePluginGitHubRepo(rec, req)
		}
		return rec
	}
	paths := map[string]string{
		"/api/v1/mcp-registry?q=routes":               `"url":"https://routes.example/mcp"`,
		"/api/v1/plugins/github?kind=skills&q=routes": `"repo":"o/r"`,
		"/api/v1/plugins/github/o/r":                  `"kind":"skill"`,
		"/api/v1/mcp-github/o/r":                      `"args":["-y","demo-mcp"]`,
	}
	for path := range paths {
		if rec := get(path, "read write"); rec.Code != http.StatusForbidden || outside != 0 {
			t.Fatalf("%s without admin = %d, %d requests left the server", path, rec.Code, outside)
		}
	}
	for path, want := range paths {
		if rec := get(path, "read write admin"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("%s = %d %s", path, rec.Code, rec.Body.String())
		}
	}
	if rec := get("/api/v1/plugins/github?kind=all&q=x", "admin"); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad kind = %d", rec.Code)
	}
}
