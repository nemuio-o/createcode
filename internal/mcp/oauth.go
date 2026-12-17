package mcp

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nemuio-o/createcode/internal/config"
)

const (
	oauthCallbackPath   = "/callback"
	oauthCallbackWait   = 5 * time.Minute
	oauthRefreshWindow  = 2 * time.Minute
	oauthDiscoveryLimit = 1 << 20
)

type OAuthConfig struct {
	ServerName          string
	ResourceMetadataURL string
	ClientID            string

	ClientMetadataURL string
	Scopes            []string
	Resource          string
}

type OAuthTokens struct {
	AccessToken   string    `json:"access_token"`
	RefreshToken  string    `json:"refresh_token,omitempty"`
	TokenType     string    `json:"token_type,omitempty"`
	ExpiresAt     time.Time `json:"expires_at"`
	ClientID      string    `json:"client_id,omitempty"`
	TokenEndpoint string    `json:"token_endpoint,omitempty"`
	Resource      string    `json:"resource,omitempty"`

	GrantedScopes []string `json:"granted_scopes,omitempty"`

	ScopeWarnings []string `json:"scope_warnings,omitempty"`
}

type StageError struct {
	Stage string
	Err   error
}

func (e *StageError) Error() string {
	if e.Stage == "" {
		return "oauth: " + e.Err.Error()
	}
	return fmt.Sprintf("oauth: %s failed: %v", e.Stage, e.Err)
}

func (e *StageError) Unwrap() error { return e.Err }

func authStage(stage string, err error) error {
	if err == nil {
		return nil
	}
	var staged *StageError
	if errors.As(err, &staged) {
		return err
	}
	return &StageError{Stage: stage, Err: err}
}

var ErrAuthInProgress = errors.New("oauth: authorization already in progress")

type PendingAuth struct {
	ServerName            string    `json:"server_name"`
	State                 string    `json:"state"`
	CodeVerifier          string    `json:"code_verifier"`
	CodeChallenge         string    `json:"code_challenge"`
	AuthorizationEndpoint string    `json:"authorization_endpoint"`
	TokenEndpoint         string    `json:"token_endpoint"`
	RegistrationEndpoint  string    `json:"registration_endpoint,omitempty"`
	ClientID              string    `json:"client_id"`
	RedirectURI           string    `json:"redirect_uri"`
	Resource              string    `json:"resource,omitempty"`
	RequestedScopes       []string  `json:"requested_scopes,omitempty"`
	CreatedAt             time.Time `json:"created_at"`
}

type ClientRegistration struct {
	ClientID      string    `json:"client_id"`
	RedirectURI   string    `json:"redirect_uri,omitempty"`
	Issuer        string    `json:"issuer,omitempty"`
	TokenEndpoint string    `json:"token_endpoint,omitempty"`
	Resource      string    `json:"resource,omitempty"`
	Scopes        []string  `json:"scopes,omitempty"`
	RegisteredAt  time.Time `json:"registered_at"`
}

type ErrOAuthRequired struct {
	ResourceMetadataURL string
}

func (e *ErrOAuthRequired) Error() string {
	if e.ResourceMetadataURL == "" {
		return "mcp: authentication required (no OAuth token available)"
	}
	return fmt.Sprintf("mcp: authentication required (no OAuth token available; resource metadata %s)", e.ResourceMetadataURL)
}

type authorizationServerMetadata struct {
	Issuer                        string   `json:"issuer"`
	AuthorizationEndpoint         string   `json:"authorization_endpoint"`
	TokenEndpoint                 string   `json:"token_endpoint"`
	RegistrationEndpoint          string   `json:"registration_endpoint"`
	ScopesSupported               []string `json:"scopes_supported"`
	CodeChallengeMethodsSupported []string `json:"code_challenge_methods_supported"`

	ClientIDMetadataDocumentSupported bool `json:"client_id_metadata_document_supported"`
}

type protectedResourceMetadata struct {
	Resource             string   `json:"resource"`
	AuthorizationServers []string `json:"authorization_servers"`
	ScopesSupported      []string `json:"scopes_supported"`
}

type tokenResponse struct {
	AccessToken      string      `json:"access_token"`
	RefreshToken     string      `json:"refresh_token"`
	TokenType        string      `json:"token_type"`
	Scope            string      `json:"scope"`
	ExpiresIn        json.Number `json:"expires_in"`
	Error            string      `json:"error"`
	ErrorDescription string      `json:"error_description"`
}

var activeAuthFlows = struct {
	sync.Mutex
	names map[string]bool
}{names: map[string]bool{}}

var oauthHTTPClient = &http.Client{
	Timeout: 20 * time.Second,

	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("oauth: too many redirects")
		}
		return checkEndpoint(req.URL.String())
	},
}

type AuthFlow struct {
	pending PendingAuth
	url     string
	key     string
	ln      net.Listener
	srv     *http.Server
	results chan callbackResult
	once    sync.Once
}

func (f *AuthFlow) URL() string { return f.url }

func (f *AuthFlow) Pending() PendingAuth {
	p := f.pending
	p.RequestedScopes = append([]string(nil), f.pending.RequestedScopes...)
	return p
}

func (f *AuthFlow) Close() {
	if f == nil {
		return
	}
	f.once.Do(func() {
		if f.srv != nil {
			_ = f.srv.Close()
		}
		if f.ln != nil {
			_ = f.ln.Close()
		}
		releaseAuthFlow(f.key)
		_ = ClearPendingAuth(f.pending.ServerName)
	})
}

func StartAuth(ctx context.Context, cfg OAuthConfig) (*AuthFlow, error) {
	name := authServerName(cfg)
	key := tokenFileKey(name)
	if err := reserveAuthFlow(key); err != nil {
		return nil, fmt.Errorf("%w: %s", ErrAuthInProgress, name)
	}
	registered := false
	defer func() {
		if !registered {
			releaseAuthFlow(key)
		}
	}()

	meta, resource, discovered, err := discoverAuthServer(ctx, cfg)
	if err != nil {
		return nil, authStage("metadata discovery", err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, authStage("callback server", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d%s", port, oauthCallbackPath)

	scopes := requestedScopes(cfg, discovered)

	clientID := strings.TrimSpace(cfg.ClientID)
	metadataURL := strings.TrimSpace(cfg.ClientMetadataURL)
	if metadataURL == "" {
		metadataURL = strings.TrimSpace(os.Getenv("CREATECODE_MCP_CLIENT_METADATA_URL"))
	}

	if clientID == "" && meta.ClientIDMetadataDocumentSupported && validClientMetadataURL(metadataURL) {
		clientID = metadataURL
	}
	if clientID == "" {
		if reg, regErr := LoadClientRegistration(name); regErr == nil && registrationCompatible(reg, meta) {
			clientID = reg.ClientID
		}
	}
	if clientID == "" {
		if meta.RegistrationEndpoint == "" {
			_ = ln.Close()
			return nil, authStage("client registration", errors.New("the authorization server supports neither client metadata documents nor dynamic client registration; set a client ID or a client metadata URL (CREATECODE_MCP_CLIENT_METADATA_URL)"))
		}
		clientID, err = registerClient(ctx, meta.RegistrationEndpoint, redirectURI, scopes)
		if err != nil {
			_ = ln.Close()
			return nil, authStage("client registration", err)
		}
		_ = SaveClientRegistration(name, &ClientRegistration{
			ClientID:      clientID,
			RedirectURI:   redirectURI,
			Issuer:        meta.Issuer,
			TokenEndpoint: meta.TokenEndpoint,
			Resource:      resource,
			Scopes:        append([]string(nil), scopes...),
			RegisteredAt:  time.Now().UTC(),
		})
	}

	verifier, err := randomBase64URL(32)
	if err != nil {
		_ = ln.Close()
		return nil, authStage("pkce generation", err)
	}
	challenge := pkceChallenge(verifier)
	state, err := randomHex(32)
	if err != nil {
		_ = ln.Close()
		return nil, authStage("pkce state generation", err)
	}

	authorizeURL, err := buildAuthorizeURL(meta.AuthorizationEndpoint, clientID, redirectURI, state, challenge, scopes, resource)
	if err != nil {
		_ = ln.Close()
		return nil, authStage("authorization URL", err)
	}

	pending := PendingAuth{
		ServerName:            name,
		State:                 state,
		CodeVerifier:          verifier,
		CodeChallenge:         challenge,
		AuthorizationEndpoint: meta.AuthorizationEndpoint,
		TokenEndpoint:         meta.TokenEndpoint,
		RegistrationEndpoint:  meta.RegistrationEndpoint,
		ClientID:              clientID,
		RedirectURI:           redirectURI,
		Resource:              resource,
		RequestedScopes:       append([]string(nil), scopes...),
		CreatedAt:             time.Now().UTC(),
	}
	if err := SavePendingAuth(&pending); err != nil {
		_ = ln.Close()
		return nil, authStage("pkce storage", err)
	}

	results := make(chan callbackResult, 1)
	mux := http.NewServeMux()
	mux.HandleFunc(oauthCallbackPath, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(state)) != 1 {
			http.Error(w, "invalid state", http.StatusBadRequest)
			sendCallback(results, callbackResult{err: errors.New("oauth: callback state does not match")})
			return
		}
		if code := q.Get("error"); code != "" {
			description := q.Get("error_description")
			if description != "" {
				code += ": " + description
			}
			http.Error(w, "authorization failed", http.StatusBadRequest)
			sendCallback(results, callbackResult{err: fmt.Errorf("oauth: authorization failed: %s", code)})
			return
		}
		if q.Get("code") == "" {
			http.Error(w, "missing code", http.StatusBadRequest)
			sendCallback(results, callbackResult{err: errors.New("oauth: callback is missing the authorization code")})
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, "<html><body>Authentication complete. You can close this window.</body></html>")
		sendCallback(results, callbackResult{code: q.Get("code"), scope: q.Get("scope")})
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()

	registered = true
	return &AuthFlow{
		pending: pending,
		url:     authorizeURL,
		key:     key,
		ln:      ln,
		srv:     srv,
		results: results,
	}, nil
}

func (f *AuthFlow) Wait(ctx context.Context) (string, string, error) {
	timer := time.NewTimer(oauthCallbackWait)
	defer timer.Stop()
	select {
	case res := <-f.results:
		if res.err != nil {
			return "", "", authStage("callback", res.err)
		}
		return res.code, res.scope, nil
	case <-timer.C:
		return "", "", authStage("callback", fmt.Errorf("timed out after %s waiting for the loopback callback", oauthCallbackWait))
	case <-ctx.Done():
		return "", "", authStage("callback", ctx.Err())
	}
}

func (f *AuthFlow) Complete(ctx context.Context, code, callbackScope string) (*OAuthTokens, error) {
	return CompleteAuth(ctx, &f.pending, code, callbackScope)
}

func CompleteAuth(ctx context.Context, pending *PendingAuth, code, callbackScope string) (*OAuthTokens, error) {
	if pending == nil {
		return nil, authStage("token exchange", errors.New("missing pending authorization"))
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, authStage("token exchange", errors.New("authorization code is empty"))
	}
	if strings.TrimSpace(pending.CodeVerifier) == "" || strings.TrimSpace(pending.TokenEndpoint) == "" {
		return nil, authStage("token exchange", errors.New("pending authorization is missing PKCE or token endpoint state"))
	}
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {pending.RedirectURI},
		"client_id":     {pending.ClientID},
		"code_verifier": {pending.CodeVerifier},
	}
	if pending.Resource != "" {
		form.Set("resource", pending.Resource)
	}
	tokens, err := exchangeToken(ctx, pending.TokenEndpoint, form)
	if err != nil {
		return nil, authStage("token exchange", err)
	}
	tokens.ClientID = pending.ClientID
	tokens.TokenEndpoint = pending.TokenEndpoint
	tokens.Resource = pending.Resource
	if tokens.TokenType == "" {
		tokens.TokenType = "Bearer"
	}
	granted := append([]string(nil), tokens.GrantedScopes...)
	if len(granted) == 0 {
		granted = parseScope(callbackScope)
	}
	if len(granted) == 0 {

		granted = append([]string(nil), pending.RequestedScopes...)
	}
	tokens.GrantedScopes = granted
	tokens.ScopeWarnings = scopeWarnings(pending.RequestedScopes, granted)
	if pending.ServerName != "" {
		_ = ClearPendingAuth(pending.ServerName)
	}
	return tokens, nil
}

func Authorize(ctx context.Context, cfg OAuthConfig, openURL func(string) error) (*OAuthTokens, error) {
	if openURL == nil {
		return nil, errors.New("oauth: openURL is required")
	}
	flow, err := StartAuth(ctx, cfg)
	if err != nil {
		return nil, err
	}
	defer flow.Close()
	if err := openURL(flow.URL()); err != nil {
		return nil, authStage("open authorization URL", err)
	}
	code, scope, err := flow.Wait(ctx)
	if err != nil {
		return nil, err
	}
	return flow.Complete(ctx, code, scope)
}

type callbackResult struct {
	code  string
	scope string
	err   error
}

func sendCallback(ch chan callbackResult, res callbackResult) {
	select {
	case ch <- res:
	default:
	}
}

func reserveAuthFlow(key string) error {
	activeAuthFlows.Lock()
	defer activeAuthFlows.Unlock()
	if activeAuthFlows.names[key] {
		return ErrAuthInProgress
	}
	activeAuthFlows.names[key] = true
	return nil
}

func releaseAuthFlow(key string) {
	activeAuthFlows.Lock()
	delete(activeAuthFlows.names, key)
	activeAuthFlows.Unlock()
}

func authServerName(cfg OAuthConfig) string {
	for _, candidate := range []string{cfg.ServerName, cfg.Resource, cfg.ResourceMetadataURL} {
		if name := strings.TrimSpace(candidate); name != "" {
			return name
		}
	}
	return "mcp"
}

func requestedScopes(cfg OAuthConfig, discovered []string) []string {
	if len(cfg.Scopes) > 0 {
		return normalizeScopes(cfg.Scopes)
	}
	if name := strings.TrimSpace(cfg.ServerName); name != "" {
		if t, err := LoadTokens(name); err == nil && len(t.GrantedScopes) > 0 {
			return normalizeScopes(t.GrantedScopes)
		}
	}
	return normalizeScopes(discovered)
}

func normalizeScopes(in []string) []string {
	var out []string
	for _, raw := range in {
		for _, field := range strings.Fields(raw) {
			out = append(out, field)
		}
	}
	return dedupeStrings(out)
}

func parseScope(raw string) []string { return normalizeScopes([]string{raw}) }

func scopeWarnings(requested, granted []string) []string {
	if len(requested) == 0 {
		return nil
	}
	have := map[string]bool{}
	for _, s := range granted {
		have[s] = true
	}
	var missing []string
	for _, s := range requested {
		if !have[s] {
			missing = append(missing, s)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return []string{fmt.Sprintf("authorization server did not grant requested scope(s): %s", strings.Join(missing, ", "))}
}

func registrationCompatible(reg *ClientRegistration, meta authorizationServerMetadata) bool {
	if reg == nil || reg.ClientID == "" {
		return false
	}
	if reg.TokenEndpoint != "" && meta.TokenEndpoint != "" && reg.TokenEndpoint != meta.TokenEndpoint {
		return false
	}
	if reg.Issuer != "" && meta.Issuer != "" && reg.Issuer != meta.Issuer {
		return false
	}
	return true
}

func Refresh(ctx context.Context, tokens *OAuthTokens) (*OAuthTokens, error) {
	if tokens == nil {
		return nil, errors.New("oauth: refresh called without tokens")
	}
	if strings.TrimSpace(tokens.RefreshToken) == "" {
		return nil, errors.New("oauth: no refresh token available")
	}
	if strings.TrimSpace(tokens.TokenEndpoint) == "" {
		return nil, errors.New("oauth: token endpoint is unknown; re-run authorization")
	}
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {tokens.RefreshToken},
	}
	if tokens.ClientID != "" {
		form.Set("client_id", tokens.ClientID)
	}
	if tokens.Resource != "" {
		form.Set("resource", tokens.Resource)
	}
	fresh, err := exchangeToken(ctx, tokens.TokenEndpoint, form)
	if err != nil {
		return nil, err
	}
	if fresh.RefreshToken == "" {
		fresh.RefreshToken = tokens.RefreshToken
	}
	if fresh.TokenType == "" {
		fresh.TokenType = "Bearer"
	}
	fresh.ClientID = tokens.ClientID
	fresh.TokenEndpoint = tokens.TokenEndpoint
	fresh.Resource = tokens.Resource
	if len(fresh.GrantedScopes) == 0 {
		fresh.GrantedScopes = append([]string(nil), tokens.GrantedScopes...)
	}
	if len(fresh.ScopeWarnings) == 0 {
		fresh.ScopeWarnings = append([]string(nil), tokens.ScopeWarnings...)
	}
	return fresh, nil
}

func exchangeToken(ctx context.Context, endpoint string, form url.Values) (*OAuthTokens, error) {
	if err := checkEndpoint(endpoint); err != nil {
		return nil, fmt.Errorf("oauth: token endpoint: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := oauthHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("oauth: token request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, oauthDiscoveryLimit))
	if err != nil {
		return nil, fmt.Errorf("oauth: read token response: %w", err)
	}
	var tr tokenResponse
	_ = json.Unmarshal(body, &tr)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		reason := tr.Error
		if reason == "" {
			reason = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return nil, fmt.Errorf("oauth: token endpoint rejected the request: %s", reason)
	}
	if tr.AccessToken == "" {
		return nil, errors.New("oauth: token endpoint returned no access token")
	}
	return &OAuthTokens{
		AccessToken:   tr.AccessToken,
		RefreshToken:  tr.RefreshToken,
		TokenType:     tr.TokenType,
		ExpiresAt:     expiryFrom(tr.ExpiresIn),
		GrantedScopes: parseScope(tr.Scope),
	}, nil
}

func expiryFrom(in json.Number) time.Time {
	if in == "" {
		return time.Time{}
	}
	secs, err := strconv.ParseFloat(in.String(), 64)
	if err != nil || secs <= 0 {
		return time.Time{}
	}
	return time.Now().Add(time.Duration(secs * float64(time.Second)))
}

func buildAuthorizeURL(endpoint, clientID, redirectURI, state, challenge string, scopes []string, resource string) (string, error) {
	if err := checkEndpoint(endpoint); err != nil {
		return "", fmt.Errorf("oauth: authorization endpoint: %w", err)
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	if len(scopes) > 0 {
		q.Set("scope", strings.Join(scopes, " "))
	}
	if resource != "" {
		q.Set("resource", resource)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func registerClient(ctx context.Context, endpoint, redirectURI string, scopes []string) (string, error) {
	if endpoint == "" {
		return "", errors.New("oauth: the authorization server offers no dynamic client registration; set a client ID")
	}
	if err := checkEndpoint(endpoint); err != nil {
		return "", fmt.Errorf("oauth: registration endpoint: %w", err)
	}
	body := map[string]any{
		"client_name":                "CreateCode",
		"redirect_uris":              []string{redirectURI},
		"token_endpoint_auth_method": "none",
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
	}
	if len(scopes) > 0 {
		body["scope"] = strings.Join(scopes, " ")
	}
	data, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := oauthHTTPClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("oauth: client registration failed: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, oauthDiscoveryLimit))
	if err != nil {
		return "", fmt.Errorf("oauth: read registration response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("oauth: client registration rejected: HTTP %d", resp.StatusCode)
	}
	var out struct {
		ClientID string `json:"client_id"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.ClientID == "" {
		return "", errors.New("oauth: registration response has no client_id")
	}
	return out.ClientID, nil
}

func discoverAuthServer(ctx context.Context, cfg OAuthConfig) (authorizationServerMetadata, string, []string, error) {
	var prm protectedResourceMetadata
	resource := strings.TrimSpace(cfg.Resource)
	for _, candidate := range protectedResourceCandidates(cfg) {
		if err := getJSON(ctx, candidate, &prm); err == nil {
			if resource == "" {
				resource = prm.Resource
			}
			break
		}
	}

	issuers := prm.AuthorizationServers
	if len(issuers) == 0 {
		switch {
		case resource != "":
			issuers = []string{originOf(resource)}
		case cfg.ResourceMetadataURL != "":
			issuers = []string{originOf(cfg.ResourceMetadataURL)}
		default:
			return authorizationServerMetadata{}, "", nil, errors.New("oauth: no authorization server could be discovered")
		}
	}

	var failures []string
	var s256Err error
	for _, issuer := range issuers {
		if issuer == "" {
			continue
		}
		for _, candidate := range authorizationServerCandidates(issuer) {
			var meta authorizationServerMetadata
			if err := getJSON(ctx, candidate, &meta); err != nil {
				failures = append(failures, fmt.Sprintf("%s: %v", candidate, err))
				continue
			}
			if err := validateASMetadata(meta); err != nil {
				if errors.Is(err, errNoS256) {
					s256Err = err
				}
				failures = append(failures, fmt.Sprintf("%s: %v", candidate, err))
				continue
			}
			return meta, resource, prm.ScopesSupported, nil
		}
	}
	if s256Err != nil {
		return authorizationServerMetadata{}, "", nil, s256Err
	}
	if len(failures) > 0 {
		return authorizationServerMetadata{}, "", nil, fmt.Errorf("oauth: no usable authorization server metadata (%s)", strings.Join(failures, "; "))
	}
	return authorizationServerMetadata{}, "", nil, errors.New("oauth: no authorization server metadata could be loaded")
}

var errNoS256 = errors.New("oauth: authorization server does not support PKCE S256")

func validateASMetadata(meta authorizationServerMetadata) error {
	if meta.AuthorizationEndpoint == "" {
		return errors.New("missing authorization_endpoint")
	}
	if meta.TokenEndpoint == "" {
		return errors.New("missing token_endpoint")
	}
	if err := checkEndpoint(meta.AuthorizationEndpoint); err != nil {
		return err
	}
	if err := checkEndpoint(meta.TokenEndpoint); err != nil {
		return err
	}
	if meta.RegistrationEndpoint != "" {
		if err := checkEndpoint(meta.RegistrationEndpoint); err != nil {
			return err
		}
	}
	if len(meta.CodeChallengeMethodsSupported) > 0 {
		ok := false
		for _, m := range meta.CodeChallengeMethodsSupported {
			if m == "S256" {
				ok = true
				break
			}
		}
		if !ok {
			return errNoS256
		}
	}
	return nil
}

func protectedResourceCandidates(cfg OAuthConfig) []string {
	var out []string
	if cfg.ResourceMetadataURL != "" {
		out = append(out, cfg.ResourceMetadataURL)
	}
	if resource := strings.TrimSpace(cfg.Resource); resource != "" {
		out = append(out, strings.TrimRight(resource, "/")+"/.well-known/oauth-protected-resource")
		out = append(out, wellKnownURL(resource, "oauth-protected-resource"))
	}
	return dedupeStrings(out)
}

func authorizationServerCandidates(issuer string) []string {
	base := strings.TrimRight(issuer, "/")
	return dedupeStrings([]string{
		base + "/.well-known/oauth-authorization-server",
		wellKnownURL(issuer, "oauth-authorization-server"),
		base + "/.well-known/openid-configuration",
		wellKnownURL(issuer, "openid-configuration"),
	})
}

func wellKnownURL(raw, name string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	path := strings.TrimSuffix(u.Path, "/")
	u.Path = "/.well-known/" + name + path
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

func originOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func dedupeStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func getJSON(ctx context.Context, raw string, dst any) error {
	if err := checkEndpoint(raw); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := oauthHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, oauthDiscoveryLimit))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return errors.New("invalid JSON")
	}
	return nil
}

func checkEndpoint(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return errors.New("invalid URL")
	}
	if u.Scheme == "https" {
		return nil
	}
	if u.Scheme == "http" && isLoopbackHost(u.Hostname()) {
		return nil
	}
	return errors.New("endpoint must use HTTPS or loopback HTTP")
}

func validClientMetadataURL(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	if u.Fragment != "" {
		return false
	}
	if strings.Trim(u.Path, "/") == "" {
		return false
	}
	return true
}

func isLoopbackHost(host string) bool {
	switch strings.ToLower(host) {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

func randomBase64URL(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func SaveTokens(serverName string, t *OAuthTokens) error {
	if t == nil {
		return errors.New("oauth: refusing to save nil tokens")
	}
	dir, err := tokenDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(t)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, tokenFileKey(serverName)+".json")
	tmp, err := os.CreateTemp(dir, ".mcp-token-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	_ = os.Chmod(path, 0o600)
	protectTokenFile(path)
	return nil
}

func LoadTokens(serverName string) (*OAuthTokens, error) {
	dir, err := tokenDir()
	if err != nil {
		return nil, err
	}
	return loadTokenFile(filepath.Join(dir, tokenFileKey(serverName)+".json"))
}

func DeleteTokens(serverName string) error {
	dir, err := tokenDir()
	if err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(dir, tokenFileKey(serverName)+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func loadTokenFile(path string) (*OAuthTokens, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var t OAuthTokens
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, fmt.Errorf("oauth: token file is invalid: %w", err)
	}
	return &t, nil
}

func tokenDir() (string, error) {
	cfgPath := config.UserConfigPath()
	if cfgPath == "" {
		return "", errors.New("oauth: user config directory is unavailable")
	}
	return filepath.Join(filepath.Dir(cfgPath), "mcp-tokens"), nil
}

func authStateDir(name string) (string, error) {
	cfgPath := config.UserConfigPath()
	if cfgPath == "" {
		return "", errors.New("oauth: user config directory is unavailable")
	}
	return filepath.Join(filepath.Dir(cfgPath), name), nil
}

func savePrivateJSON(dirName, key string, v any) error {
	dir, err := authStateDir(dirName)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".mcp-auth-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	path := filepath.Join(dir, key+".json")
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	_ = os.Chmod(path, 0o600)
	protectTokenFile(path)
	return nil
}

func savePrivateJSONFile(dirName, key string) (string, error) {
	dir, err := authStateDir(dirName)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, key+".json"), nil
}

func SavePendingAuth(p *PendingAuth) error {
	if p == nil {
		return errors.New("oauth: refusing to save nil pending authorization")
	}
	if strings.TrimSpace(p.ServerName) == "" {
		return errors.New("oauth: pending authorization has no server name")
	}
	key := tokenFileKey(p.ServerName)
	return savePrivateJSON("mcp-auth", key, p)
}

func LoadPendingAuth(serverName string) (*PendingAuth, error) {
	path, err := savePrivateJSONFile("mcp-auth", tokenFileKey(serverName))
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var p PendingAuth
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("oauth: pending authorization is invalid: %w", err)
	}
	if p.ServerName != "" && p.ServerName != serverName {
		return nil, fmt.Errorf("oauth: pending authorization belongs to %q, not %q", p.ServerName, serverName)
	}
	return &p, nil
}

func ClearPendingAuth(serverName string) error {
	path, err := savePrivateJSONFile("mcp-auth", tokenFileKey(serverName))
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func SaveClientRegistration(serverName string, reg *ClientRegistration) error {
	if reg == nil || strings.TrimSpace(reg.ClientID) == "" {
		return errors.New("oauth: refusing to save an empty client registration")
	}
	return savePrivateJSON("mcp-clients", tokenFileKey(serverName), reg)
}

func LoadClientRegistration(serverName string) (*ClientRegistration, error) {
	path, err := savePrivateJSONFile("mcp-clients", tokenFileKey(serverName))
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var reg ClientRegistration
	if err := json.Unmarshal(data, &reg); err != nil {
		return nil, fmt.Errorf("oauth: client registration is invalid: %w", err)
	}
	if reg.ClientID == "" {
		return nil, errors.New("oauth: client registration has no client_id")
	}
	return &reg, nil
}

// DeleteClientRegistration removes a saved dynamic client registration.
func DeleteClientRegistration(serverName string) error {
	path, err := savePrivateJSONFile("mcp-clients", tokenFileKey(serverName))
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

var tokenKeyPattern = regexp.MustCompile(`^[a-z0-9_-]+$`)

func tokenFileKey(serverName string) string {
	lower := strings.ToLower(strings.TrimSpace(serverName))
	if tokenKeyPattern.MatchString(lower) {
		return lower
	}
	sum := sha256.Sum256([]byte(serverName))
	return hex.EncodeToString(sum[:])
}

func protectTokenFile(path string) {
	if runtime.GOOS != "windows" {
		return
	}
	user := os.Getenv("USERNAME")
	if user == "" {
		return
	}
	_ = exec.Command("icacls", path, "/inheritance:r", "/grant:r", user+":F").Run()
}

func loadTokensForResource(resource string) (*OAuthTokens, string, error) {
	key := tokenFileKey(resource)
	if t, err := LoadTokens(key); err == nil {
		return t, key, nil
	}
	dir, err := tokenDir()
	if err != nil {
		return nil, "", err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, "", err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		t, err := loadTokenFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		if t.Resource != "" && sameResource(t.Resource, resource) {
			return t, strings.TrimSuffix(e.Name(), ".json"), nil
		}
	}
	return nil, "", os.ErrNotExist
}

func sameResource(a, b string) bool {
	if a == b {
		return true
	}
	au, err := url.Parse(a)
	if err != nil {
		return false
	}
	bu, err := url.Parse(b)
	if err != nil {
		return false
	}
	return strings.EqualFold(au.Scheme, bu.Scheme) &&
		strings.EqualFold(au.Host, bu.Host) &&
		strings.TrimSuffix(au.Path, "/") == strings.TrimSuffix(bu.Path, "/")
}

func tokenFresh(t *OAuthTokens) bool {
	if t == nil || t.AccessToken == "" {
		return false
	}

	if t.ExpiresAt.IsZero() {
		return true
	}
	return t.ExpiresAt.After(time.Now().Add(oauthRefreshWindow))
}

func savedAccessToken(resource string) string {
	t, _, err := loadTokensForResource(resource)
	if err != nil || !tokenFresh(t) {
		return ""
	}
	return t.AccessToken
}

func oauthTokenForResource(ctx context.Context, resource, metadataURL string) (string, error) {
	required := &ErrOAuthRequired{ResourceMetadataURL: metadataURL}
	t, key, err := loadTokensForResource(resource)
	if err != nil {
		return "", required
	}
	if tokenFresh(t) {
		return t.AccessToken, nil
	}
	if t.RefreshToken == "" {
		return "", required
	}
	fresh, err := Refresh(ctx, t)
	if err != nil {
		return "", required
	}
	_ = SaveTokens(key, fresh)
	return fresh.AccessToken, nil
}

var resourceMetadataPattern = regexp.MustCompile(`(?i)resource_metadata\s*=\s*"([^"]+)"`)

func resourceMetadataFromHeader(header string) string {
	m := resourceMetadataPattern.FindStringSubmatch(header)
	if len(m) != 2 {
		return ""
	}
	return m[1]
}
