package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type oauthTestAS struct {
	srv *httptest.Server

	mu                   sync.Mutex
	challenge            string
	authorizeState       string
	redirectURI          string
	clientID             string
	registrationRedirect string
	registrationMethod   string
	registrationGrants   []string
	verifier             string
	accessToken          string
	refreshToken         string
	tokenScope           string
	tokenError           string
	noRegistration       bool
	cimd                 bool
	registrationCalls    int
	tokenCalls           int
	refreshCalls         int
}

func newOAuthTestAS(t *testing.T) *oauthTestAS {
	t.Helper()
	as := &oauthTestAS{clientID: "client-test", accessToken: "access-1", refreshToken: "refresh-1"}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/oauth-protected-resource", func(w http.ResponseWriter, r *http.Request) {
		oauthTestJSON(w, map[string]any{
			"resource":              as.srv.URL,
			"authorization_servers": []string{as.srv.URL},
			"scopes_supported":      []string{"mcp"},
		})
	})
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		meta := map[string]any{
			"issuer":                           as.srv.URL,
			"authorization_endpoint":           as.srv.URL + "/authorize",
			"token_endpoint":                   as.srv.URL + "/token",
			"code_challenge_methods_supported": []string{"S256"},
			"scopes_supported":                 []string{"mcp"},
		}
		if !as.noRegistration {
			meta["registration_endpoint"] = as.srv.URL + "/register"
		}
		if as.cimd {
			meta["client_id_metadata_document_supported"] = true
		}
		oauthTestJSON(w, meta)
	})
	mux.HandleFunc("/register", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			RedirectURIs            []string `json:"redirect_uris"`
			TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
			GrantTypes              []string `json:"grant_types"`
			ResponseTypes           []string `json:"response_types"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		as.mu.Lock()
		as.registrationCalls++
		as.registrationMethod = req.TokenEndpointAuthMethod
		as.registrationGrants = req.GrantTypes
		if len(req.RedirectURIs) > 0 {
			as.registrationRedirect = req.RedirectURIs[0]
		}
		as.mu.Unlock()
		oauthTestJSON(w, map[string]any{"client_id": as.clientID})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		switch r.PostForm.Get("grant_type") {
		case "authorization_code":
			as.mu.Lock()
			as.tokenCalls++
			challenge := as.challenge
			redirectURI := as.redirectURI
			tokenError := as.tokenError
			as.verifier = r.PostForm.Get("code_verifier")
			as.mu.Unlock()
			if tokenError != "" {
				oauthTestError(w, tokenError)
				return
			}
			if r.PostForm.Get("code") != "code-1" ||
				r.PostForm.Get("redirect_uri") != redirectURI ||
				r.PostForm.Get("client_id") != as.clientID ||
				challenge == "" || pkceChallenge(as.verifier) != challenge {
				oauthTestError(w, "invalid_grant")
				return
			}
			resp := map[string]any{
				"access_token":  as.accessToken,
				"refresh_token": as.refreshToken,
				"token_type":    "Bearer",
				"expires_in":    3600,
			}
			if as.tokenScope != "" {
				resp["scope"] = as.tokenScope
			}
			oauthTestJSON(w, resp)
		case "refresh_token":
			as.mu.Lock()
			as.refreshCalls++
			want := as.refreshToken
			as.mu.Unlock()
			if r.PostForm.Get("refresh_token") != want {
				oauthTestError(w, "invalid_grant")
				return
			}
			as.mu.Lock()
			as.accessToken = "access-2"
			as.refreshToken = "refresh-2"
			as.mu.Unlock()
			oauthTestJSON(w, map[string]any{
				"access_token":  "access-2",
				"refresh_token": "refresh-2",
				"token_type":    "Bearer",
				"expires_in":    60,
			})
		default:
			oauthTestError(w, "unsupported_grant_type")
		}
	})
	as.srv = httptest.NewServer(mux)
	t.Cleanup(as.srv.Close)
	return as
}

func oauthTestJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func oauthTestError(w http.ResponseWriter, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	_, _ = fmt.Fprintf(w, `{"error":%q}`, code)
}

func (as *oauthTestAS) config() OAuthConfig {
	return OAuthConfig{
		ServerName:          "remote",
		ResourceMetadataURL: as.srv.URL + "/.well-known/oauth-protected-resource",
		Resource:            as.srv.URL,
		Scopes:              []string{"mcp"},
	}
}

func TestOAuthAuthorizeDiscoveryDCRPKCE(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	as := newOAuthTestAS(t)
	cfg := as.config()

	var challenge, state, redirect string
	tokens, err := Authorize(context.Background(), cfg, func(raw string) error {
		u, err := url.Parse(raw)
		if err != nil {
			return err
		}
		if u.Path != "/authorize" {
			t.Fatalf("authorize path = %q", u.Path)
		}
		q := u.Query()
		if got := q.Get("response_type"); got != "code" {
			t.Fatalf("response_type = %q", got)
		}
		if got := q.Get("client_id"); got != "client-test" {
			t.Fatalf("client_id = %q", got)
		}
		if got := q.Get("code_challenge_method"); got != "S256" {
			t.Fatalf("code_challenge_method = %q", got)
		}
		if got := q.Get("scope"); got != "mcp" {
			t.Fatalf("scope = %q", got)
		}
		if got := q.Get("resource"); got != as.srv.URL {
			t.Fatalf("resource = %q", got)
		}
		challenge = q.Get("code_challenge")
		state = q.Get("state")
		redirect = q.Get("redirect_uri")
		if len(state) != 64 {
			t.Fatalf("state length = %d", len(state))
		}
		if challenge == "" || !strings.HasPrefix(redirect, "http://127.0.0.1:") || !strings.HasSuffix(redirect, "/callback") {
			t.Fatalf("challenge=%q redirect=%q", challenge, redirect)
		}
		as.mu.Lock()
		as.challenge = challenge
		as.authorizeState = state
		as.redirectURI = redirect
		as.mu.Unlock()
		resp, err := http.Get(redirect + "?code=code-1&state=" + url.QueryEscape(state))
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("callback status %d", resp.StatusCode)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if tokens.AccessToken != "access-1" || tokens.RefreshToken != "refresh-1" || tokens.TokenType != "Bearer" {
		t.Fatalf("tokens = %+v", tokens)
	}
	if tokens.ClientID != "client-test" || tokens.TokenEndpoint != as.srv.URL+"/token" || tokens.Resource != as.srv.URL {
		t.Fatalf("token metadata = %+v", tokens)
	}
	if tokens.ExpiresAt.Before(time.Now().Add(50 * time.Minute)) {
		t.Fatalf("expires_at = %v", tokens.ExpiresAt)
	}
	as.mu.Lock()
	verifier := as.verifier
	regRedirect := as.registrationRedirect
	regMethod := as.registrationMethod
	regGrants := append([]string(nil), as.registrationGrants...)
	as.mu.Unlock()
	if verifier == "" || pkceChallenge(verifier) != challenge {
		t.Fatalf("exchanged verifier does not match challenge")
	}
	if regRedirect != redirect || regMethod != "none" || len(regGrants) != 2 {
		t.Fatalf("registration redirect=%q method=%q grants=%v", regRedirect, regMethod, regGrants)
	}
}

func TestOAuthStateMismatchRejected(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	as := newOAuthTestAS(t)
	_, err := Authorize(context.Background(), as.config(), func(raw string) error {
		u, err := url.Parse(raw)
		if err != nil {
			return err
		}
		q := u.Query()
		as.mu.Lock()
		as.challenge = q.Get("code_challenge")
		as.redirectURI = q.Get("redirect_uri")
		as.mu.Unlock()
		resp, err := http.Get(q.Get("redirect_uri") + "?code=code-1&state=wrong")
		if err != nil {
			return err
		}
		resp.Body.Close()
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "state") {
		t.Fatalf("error = %v, want state rejection", err)
	}
	as.mu.Lock()
	calls := as.tokenCalls
	as.mu.Unlock()
	if calls != 0 {
		t.Fatalf("token endpoint called %d times after state mismatch", calls)
	}
}

func TestOAuthRefreshRotatesTokens(t *testing.T) {
	as := newOAuthTestAS(t)
	old := &OAuthTokens{
		AccessToken:   "access-1",
		RefreshToken:  "refresh-1",
		TokenType:     "Bearer",
		ExpiresAt:     time.Now().Add(-time.Minute),
		ClientID:      "client-test",
		TokenEndpoint: as.srv.URL + "/token",
		Resource:      as.srv.URL,
	}
	fresh, err := Refresh(context.Background(), old)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.AccessToken != "access-2" || fresh.RefreshToken != "refresh-2" {
		t.Fatalf("tokens = %+v", fresh)
	}
	if fresh.ClientID != "client-test" || fresh.TokenEndpoint != old.TokenEndpoint || fresh.Resource != old.Resource {
		t.Fatalf("metadata not preserved: %+v", fresh)
	}
	if fresh.ExpiresAt.Before(time.Now().Add(30 * time.Second)) {
		t.Fatalf("expires_at = %v", fresh.ExpiresAt)
	}
	as.mu.Lock()
	calls := as.refreshCalls
	as.mu.Unlock()
	if calls != 1 {
		t.Fatalf("refresh calls = %d", calls)
	}
}

func TestTokenStoreRoundTripAndPermissions(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(dir, "config"))
	want := &OAuthTokens{
		AccessToken:   "access",
		RefreshToken:  "refresh",
		TokenType:     "Bearer",
		ExpiresAt:     time.Now().UTC().Add(time.Hour).Truncate(time.Second),
		ClientID:      "client",
		TokenEndpoint: "https://as.example/token",
		Resource:      "https://mcp.example/mcp",
	}
	if err := SaveTokens("alpha-server", want); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "mcp-tokens", "alpha-server.json")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("token file missing: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o, want 600", info.Mode().Perm())
	}
	got, err := LoadTokens("alpha-server")
	if err != nil {
		t.Fatal(err)
	}
	if got.AccessToken != want.AccessToken || got.RefreshToken != want.RefreshToken ||
		got.ClientID != want.ClientID || got.TokenEndpoint != want.TokenEndpoint ||
		got.Resource != want.Resource || !got.ExpiresAt.Equal(want.ExpiresAt) {
		t.Fatalf("loaded = %+v", got)
	}

	weird := "My Server!"
	if err := SaveTokens(weird, want); err != nil {
		t.Fatal(err)
	}
	got, err = LoadTokens(weird)
	if err != nil {
		t.Fatal(err)
	}
	if got.AccessToken != want.AccessToken {
		t.Fatalf("hashed-name round trip = %+v", got)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "mcp-tokens"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("token files = %d, want 2", len(entries))
	}
}

func TestOAuth401RetryUsesSavedToken(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(dir, "config"))
	var mu sync.Mutex
	var attempts int
	var auths []string
	prm := "https://as.example/.well-known/oauth-protected-resource"
	rs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		attempts++
		n := attempts
		auths = append(auths, r.Header.Get("Authorization"))
		mu.Unlock()
		if n == 1 {
			w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+prm+`"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("Authorization") != "Bearer good-token" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		var req rpcRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "initialize":
			_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"2025-03-26","capabilities":{}}}`, req.ID)
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		default:
			http.Error(w, "unknown method", http.StatusNotFound)
		}
	}))
	defer rs.Close()
	if err := SaveTokens(rs.URL, &OAuthTokens{
		AccessToken: "good-token",
		ExpiresAt:   time.Now().Add(time.Hour),
		Resource:    rs.URL,
	}); err != nil {
		t.Fatal(err)
	}
	sess, err := Start(context.Background(), ServerConfig{Type: "http", URL: rs.URL})
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if err := sess.Initialize(); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if attempts < 2 {
		t.Fatalf("attempts = %d, want a retry", attempts)
	}
	if auths[len(auths)-1] != "Bearer good-token" {
		t.Fatalf("retry authorization = %q", auths[len(auths)-1])
	}
}

func TestOAuthRequiredErrorWhenNoToken(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	prm := "https://as.example/.well-known/oauth-protected-resource"
	rs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+prm+`"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer rs.Close()
	sess, err := Start(context.Background(), ServerConfig{Type: "http", URL: rs.URL})
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	err = sess.Initialize()
	var required *ErrOAuthRequired
	if !errors.As(err, &required) {
		t.Fatalf("error = %v, want ErrOAuthRequired", err)
	}
	if required.ResourceMetadataURL != prm {
		t.Fatalf("resource metadata = %q", required.ResourceMetadataURL)
	}
}

func oauthTestDrive(as *oauthTestAS) func(string) error {
	return func(raw string) error {
		u, err := url.Parse(raw)
		if err != nil {
			return err
		}
		q := u.Query()
		as.mu.Lock()
		as.challenge = q.Get("code_challenge")
		as.redirectURI = q.Get("redirect_uri")
		as.mu.Unlock()
		resp, err := http.Get(q.Get("redirect_uri") + "?code=code-1&state=" + url.QueryEscape(q.Get("state")))
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("callback status %d", resp.StatusCode)
		}
		return nil
	}
}

func TestStartAuthPersistsPKCEAndRejectsDoubleStart(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(dir, "config"))
	as := newOAuthTestAS(t)
	flow, err := StartAuth(context.Background(), as.config())
	if err != nil {
		t.Fatal(err)
	}
	defer flow.Close()

	pending := flow.Pending()
	if pending.CodeVerifier == "" || pending.CodeChallenge == "" || pending.State == "" {
		t.Fatalf("pending PKCE state is incomplete: %+v", pending)
	}
	if pkceChallenge(pending.CodeVerifier) != pending.CodeChallenge {
		t.Fatal("persisted verifier does not match its S256 challenge")
	}
	path := filepath.Join(dir, "mcp-auth", tokenFileKey("remote")+".json")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("pending authorization file missing: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("pending file mode = %o, want 600", info.Mode().Perm())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var stored PendingAuth
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.CodeVerifier != pending.CodeVerifier || stored.State != pending.State {
		t.Fatalf("stored pending = %+v, want %+v", stored, pending)
	}

	if _, err := StartAuth(context.Background(), as.config()); !errors.Is(err, ErrAuthInProgress) {
		t.Fatalf("second StartAuth error = %v, want ErrAuthInProgress", err)
	}
}

func TestOAuthGrantedScopeWarnsAndIsReused(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(dir, "config"))
	as := newOAuthTestAS(t)
	as.tokenScope = "read"

	cfg := as.config()
	cfg.Scopes = []string{"read", "write"}
	tokens, err := Authorize(context.Background(), cfg, oauthTestDrive(as))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(tokens.GrantedScopes, " "); got != "read" {
		t.Fatalf("granted scopes = %q, want read", got)
	}
	if len(tokens.ScopeWarnings) != 1 || !strings.Contains(tokens.ScopeWarnings[0], "write") {
		t.Fatalf("scope warnings = %v, want a warning about write", tokens.ScopeWarnings)
	}
	if err := SaveTokens("remote", tokens); err != nil {
		t.Fatal(err)
	}

	next := as.config()
	next.Scopes = nil
	flow, err := StartAuth(context.Background(), next)
	if err != nil {
		t.Fatal(err)
	}
	defer flow.Close()
	u, err := url.Parse(flow.URL())
	if err != nil {
		t.Fatal(err)
	}
	if got := u.Query().Get("scope"); got != "read" {
		t.Fatalf("next authorization scope = %q, want the granted scope read", got)
	}
}

func TestOAuthClientRegistrationFailureIsStaged(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	as := newOAuthTestAS(t)
	as.noRegistration = true
	_, err := StartAuth(context.Background(), as.config())
	if err == nil {
		t.Fatal("StartAuth without a registration endpoint: err = nil")
	}
	var staged *StageError
	if !errors.As(err, &staged) || staged.Stage != "client registration" {
		t.Fatalf("error = %v, want client registration stage", err)
	}
	if !strings.Contains(err.Error(), "dynamic client registration") {
		t.Fatalf("error = %v, want DCR guidance", err)
	}
}

func TestOAuthCIMDUsedWhenAdvertised(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	as := newOAuthTestAS(t)
	as.cimd = true
	cfg := as.config()
	cfg.ClientMetadataURL = "https://client.example/app"

	flow, err := StartAuth(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer flow.Close()
	u, err := url.Parse(flow.URL())
	if err != nil {
		t.Fatal(err)
	}
	if got := u.Query().Get("client_id"); got != cfg.ClientMetadataURL {
		t.Fatalf("client_id = %q, want the metadata URL %q", got, cfg.ClientMetadataURL)
	}
	as.mu.Lock()
	calls := as.registrationCalls
	as.mu.Unlock()
	if calls != 0 {
		t.Fatalf("dynamic registration must not be called for CIMD, got %d calls", calls)
	}
	if _, err := LoadClientRegistration("remote"); err == nil {
		t.Fatal("CIMD must not persist a client registration")
	}
}

func TestOAuthDCRWhenCIMDNotAdvertised(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	as := newOAuthTestAS(t)
	cfg := as.config()
	cfg.ClientMetadataURL = "https://client.example/app"

	flow, err := StartAuth(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer flow.Close()
	u, err := url.Parse(flow.URL())
	if err != nil {
		t.Fatal(err)
	}
	if got := u.Query().Get("client_id"); got != "client-test" {
		t.Fatalf("client_id = %q, want the registered client-test", got)
	}
	as.mu.Lock()
	calls := as.registrationCalls
	as.mu.Unlock()
	if calls != 1 {
		t.Fatalf("dynamic registration calls = %d, want 1", calls)
	}
}

func TestOAuthDCRWhenMetadataURLInvalid(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	as := newOAuthTestAS(t)
	as.cimd = true
	cfg := as.config()
	cfg.ClientMetadataURL = "http://client.example/app"

	flow, err := StartAuth(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer flow.Close()
	u, err := url.Parse(flow.URL())
	if err != nil {
		t.Fatal(err)
	}
	if got := u.Query().Get("client_id"); got != "client-test" {
		t.Fatalf("an invalid (http) metadata URL must be ignored; client_id = %q", got)
	}
	as.mu.Lock()
	calls := as.registrationCalls
	as.mu.Unlock()
	if calls != 1 {
		t.Fatalf("dynamic registration calls = %d, want 1", calls)
	}
}

func TestOAuthTokenExchangeFailureIsStaged(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	as := newOAuthTestAS(t)
	as.tokenError = "invalid_grant"
	_, err := Authorize(context.Background(), as.config(), oauthTestDrive(as))
	if err == nil {
		t.Fatal("Authorize with a rejecting token endpoint: err = nil")
	}
	var staged *StageError
	if !errors.As(err, &staged) || staged.Stage != "token exchange" {
		t.Fatalf("error = %v, want token exchange stage", err)
	}
	if !strings.Contains(err.Error(), "invalid_grant") {
		t.Fatalf("error = %v, want the server error", err)
	}
}

func TestPendingAuthIsKeyedByServerName(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(dir, "config"))
	alpha := &PendingAuth{ServerName: "alpha", State: "state-a", CodeVerifier: "verifier-a", CreatedAt: time.Now()}
	beta := &PendingAuth{ServerName: "beta", State: "state-b", CodeVerifier: "verifier-b", CreatedAt: time.Now()}
	if err := SavePendingAuth(alpha); err != nil {
		t.Fatal(err)
	}
	if err := SavePendingAuth(beta); err != nil {
		t.Fatal(err)
	}
	got, err := LoadPendingAuth("alpha")
	if err != nil {
		t.Fatal(err)
	}
	if got.State != "state-a" || got.CodeVerifier != "verifier-a" {
		t.Fatalf("alpha pending = %+v", got)
	}
	if _, err := LoadPendingAuth("gamma"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("gamma pending error = %v, want not exist", err)
	}

	tampered := filepath.Join(dir, "mcp-auth", tokenFileKey("alpha")+".json")
	if err := os.WriteFile(tampered, []byte(`{"server_name":"beta","state":"state-b"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPendingAuth("alpha"); err == nil || !strings.Contains(err.Error(), "belongs to") {
		t.Fatalf("tampered pending error = %v, want a name mismatch", err)
	}
}

func TestOAuthClientRegistrationIsReused(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	as := newOAuthTestAS(t)
	first, err := StartAuth(context.Background(), as.config())
	if err != nil {
		t.Fatal(err)
	}
	clientID := first.Pending().ClientID
	first.Close()
	if clientID != "client-test" {
		t.Fatalf("registered client_id = %q", clientID)
	}

	// Once registered, discovery without a registration endpoint must still
	// work because the saved client_id is reused.
	as.noRegistration = true
	second, err := StartAuth(context.Background(), as.config())
	if err != nil {
		t.Fatalf("StartAuth after DCR: %v", err)
	}
	defer second.Close()
	if got := second.Pending().ClientID; got != clientID {
		t.Fatalf("reused client_id = %q, want %q", got, clientID)
	}
}
