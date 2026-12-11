package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/mcp"
)

// fakeAuthorizationServer is an MCP resource and OAuth authorization server in
// one. /authorize approves at once and redirects to the loopback callback, the
// way a browser would after the user clicks "Allow".
func fakeAuthorizationServer(t *testing.T) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/oauth-protected-resource", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"resource":%q,"authorization_servers":[%q]}`, srv.URL, srv.URL)
	})
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"issuer":%q,"authorization_endpoint":%q,"token_endpoint":%q,"registration_endpoint":%q,"code_challenge_methods_supported":["S256"]}`,
			srv.URL, srv.URL+"/authorize", srv.URL+"/token", srv.URL+"/register")
	})
	mux.HandleFunc("/register", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"client_id":"desktop-client"}`)
	})
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		back, err := url.Parse(q.Get("redirect_uri"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		v := back.Query()
		if q.Get("deny") != "" {
			v.Set("error", "access_denied")
		} else {
			v.Set("code", "code-1")
		}
		v.Set("state", q.Get("state"))
		back.RawQuery = v.Encode()
		http.Redirect(w, r, back.String(), http.StatusFound)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil || r.PostForm.Get("code") != "code-1" || r.PostForm.Get("code_verifier") == "" {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		fmt.Fprint(w, `{"access_token":"desktop-access","refresh_token":"desktop-refresh","token_type":"Bearer","expires_in":3600}`)
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestMCPAuthEndpoint(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(root, "config"))
	as := fakeAuthorizationServer(t)
	work := filepath.Join(root, "work")
	if err := os.MkdirAll(filepath.Join(work, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"servers":{"remote":{"type":"http","url":%q},"local":{"command":"echo"}}}`, as.URL)
	if err := os.WriteFile(filepath.Join(work, ".createcode", "mcp.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	s := newTestServer(t, 2, time.Second)
	s.token = "root-token"
	if err := s.st.SeedAPIToken(context.Background(), "api-admin", "read write admin", hashToken("admin-token")); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	cwd := "?cwd=" + url.QueryEscape(work)

	do := func(method, token, path, body string) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Idempotency-Key", fmt.Sprintf("k-%d", time.Now().UnixNano()))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	status := func() map[string]any {
		t.Helper()
		code, out := do(http.MethodGet, "root-token", "/api/v1/mcp/auth"+cwd+"&name=remote", "")
		if code != http.StatusOK {
			t.Fatalf("status: %d %v", code, out)
		}
		return out
	}

	if code, out := do(http.MethodPost, "admin-token", "/api/v1/mcp/auth"+cwd, `{"name":"remote","action":"start"}`); code != http.StatusForbidden || out["code"] != "operator_only" {
		t.Fatalf("API token start: %d %v, want 403 operator_only", code, out)
	}
	if code, _ := do(http.MethodPost, "root-token", "/api/v1/mcp/auth"+cwd, `{"name":"local","action":"start"}`); code != http.StatusBadRequest {
		t.Fatalf("stdio server start: %d, want 400", code)
	}
	if code, _ := do(http.MethodPost, "root-token", "/api/v1/mcp/auth"+cwd, `{"name":"missing","action":"start"}`); code != http.StatusNotFound {
		t.Fatalf("unknown server start: %d, want 404", code)
	}
	if got := status()["status"]; got != "signed_out" {
		t.Fatalf("initial status = %v, want signed_out", got)
	}

	// Start, then cancel: the pending sign-in goes away.
	code, out := do(http.MethodPost, "root-token", "/api/v1/mcp/auth"+cwd, `{"name":"remote","action":"start"}`)
	if code != http.StatusOK || out["status"] != "pending" || !strings.HasPrefix(fmt.Sprint(out["url"]), as.URL+"/authorize?") {
		t.Fatalf("start: %d %v", code, out)
	}
	if again, out2 := do(http.MethodPost, "root-token", "/api/v1/mcp/auth"+cwd, `{"name":"remote","action":"start"}`); again != http.StatusOK || out2["url"] != out["url"] {
		t.Fatalf("second start should return the same pending url: %d %v", again, out2)
	}
	if code, out := do(http.MethodPost, "root-token", "/api/v1/mcp/auth"+cwd, `{"name":"remote","action":"cancel"}`); code != http.StatusOK || out["status"] != "signed_out" {
		t.Fatalf("cancel: %d %v", code, out)
	}

	// Start again and follow the authorization URL like a browser would.
	_, out = do(http.MethodPost, "root-token", "/api/v1/mcp/auth"+cwd, `{"name":"remote","action":"start"}`)
	resp, err := http.Get(fmt.Sprint(out["url"]))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	deadline := time.Now().Add(5 * time.Second)
	for status()["status"] != "signed_in" {
		if time.Now().After(deadline) {
			t.Fatalf("sign-in did not finish: %v", status())
		}
		time.Sleep(20 * time.Millisecond)
	}
	tokens, err := mcp.LoadTokens("remote")
	if err != nil || tokens.AccessToken != "desktop-access" {
		t.Fatalf("saved tokens = %+v, %v", tokens, err)
	}

	// The server list reports the sign-in without exposing the token.
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/mcp"+cwd, nil)
	req.Header.Set("Authorization", "Bearer root-token")
	listResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw := new(strings.Builder)
	_, _ = fmt.Fprint(raw, mcpAuthBody(t, listResp))
	if strings.Contains(raw.String(), "desktop-access") || strings.Contains(raw.String(), "desktop-refresh") {
		t.Fatal("GET /mcp leaked a token")
	}
	if !strings.Contains(raw.String(), `"signedIn":true`) {
		t.Fatalf("GET /mcp does not report the sign-in: %s", raw.String())
	}

	// Sign out removes the saved token.
	if code, out := do(http.MethodPost, "root-token", "/api/v1/mcp/auth"+cwd, `{"name":"remote","action":"signout"}`); code != http.StatusOK || out["status"] != "signed_out" {
		t.Fatalf("signout: %d %v", code, out)
	}
	if _, err := mcp.LoadTokens("remote"); !os.IsNotExist(err) {
		t.Fatalf("token still saved after sign-out: %v", err)
	}
}

func mcpAuthBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
