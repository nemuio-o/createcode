package server

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A tailnet session must always carry the WhoIs login that minted it; an
// unbound tailnet session is never usable.
func TestTailnetSessionRequiresBoundLogin(t *testing.T) {
	store := newWebSessionStore()
	id, _, err := store.Mint(operatorAuthInfo(), "pair", listenerTailnet, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := store.Lookup(id, listenerTailnet, "owner@example.com"); ok {
		t.Fatal("unbound tailnet session was accepted for a WhoIs login")
	}
	if _, ok := store.Lookup(id, listenerTailnet, ""); ok {
		t.Fatal("unbound tailnet session was accepted without a WhoIs login")
	}
	bound, _, err := store.Mint(operatorAuthInfo(), "tailscale", listenerTailnet, "owner@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := store.Lookup(bound, listenerTailnet, "owner@example.com"); !ok {
		t.Fatal("bound tailnet session was rejected for its own login")
	}
}

// In-process dispatch keeps the browser's RemoteAddr so per-IP controls see the
// real client instead of an empty address.
func TestDesktopRequestKeepsRemoteAddr(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	var seen string
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.RemoteAddr
		w.WriteHeader(http.StatusNoContent)
	})
	id, csrf, err := s.sessions.Mint(operatorAuthInfo(), "token", listenerLoopback, "")
	if err != nil {
		t.Fatal(err)
	}
	body := `{"method":"GET","path":"/api/v1/version"}`
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8090/desktop-api/request", strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:50123"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://127.0.0.1:8090")
	req.Header.Set("X-CreateCode-CSRF", csrf)
	req.AddCookie(&http.Cookie{Name: webSessionCookiePlain, Value: id})
	rec := httptest.NewRecorder()
	s.desktopRequest(rec, req, api)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if seen != "127.0.0.1:50123" {
		t.Fatalf("inner RemoteAddr = %q", seen)
	}
}

// Uploads write into a session workspace, so only admin callers may use them.
func TestUploadRequiresAdminScope(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	if err := s.st.SeedAPIToken(context.Background(), "writer", "read write", hashToken("wt")); err != nil {
		t.Fatal(err)
	}
	workspace := t.TempDir()
	sessionID, err := s.st.CreateSession(context.Background(), "upload", workspace, "model")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/uploads?sessionID="+sessionID, bytes.NewReader([]byte("hello")))
	req.Header.Set("Authorization", "Bearer wt")
	req.Header.Set("X-Filename", "note.txt")
	req.Header.Set("Idempotency-Key", "upload-1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-admin upload = %d, want 403", resp.StatusCode)
	}
}

// A replayed Idempotency-Key must never return a cached pairing link: the
// cache is keyed by the server token, not the caller, so a non-operator would
// otherwise receive the operator's single-use link.
func TestWebPairingsBypassIdempotencyCache(t *testing.T) {
	s, ts := newWebTestServer(t)
	if err := s.st.SeedAPIToken(context.Background(), "writer", "read write", hashToken("wt")); err != nil {
		t.Fatal(err)
	}
	first := doRequest(t, http.MethodPost, ts.URL+"/api/v1/web/pairings", "", map[string]string{
		"Authorization": "Bearer root", "Idempotency-Key": "pair-replay",
	})
	first.Body.Close()
	if first.StatusCode != http.StatusCreated {
		t.Fatalf("operator issuance = %d", first.StatusCode)
	}
	replay := doRequest(t, http.MethodPost, ts.URL+"/api/v1/web/pairings", "", map[string]string{
		"Authorization": "Bearer wt", "Idempotency-Key": "pair-replay",
	})
	replay.Body.Close()
	if replay.StatusCode != http.StatusForbidden {
		t.Fatalf("non-operator replay = %d, want 403", replay.StatusCode)
	}
}

// Token logins on the tailnet listener are bound to the caller's WhoIs login,
// so the minted session stays usable there.
func TestTailnetTokenLoginSessionIsUsable(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	identity := tailnetIdentity{LoginName: "owner@example.com", NodeName: "phone"}
	ctx := withTailnetIdentity(withListenerKind(context.Background(), listenerTailnet), identity)
	id, _, err := s.sessions.Mint(operatorAuthInfo(), "token", listenerKindFrom(ctx), tailnetLoginFrom(ctx))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.sessions.Lookup(id, listenerTailnet, "owner@example.com"); !ok {
		t.Fatal("token session minted on the tailnet listener was rejected")
	}
	if _, ok := s.sessions.Lookup(id, listenerTailnet, "other@example.com"); ok {
		t.Fatal("token session accepted for a different tailnet login")
	}
}

// An oversized upload that carries an Idempotency-Key is cut off by the
// idempotency buffer and answered with 413 instead of being held in memory.
func TestIdempotentUploadOversizeIs413(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	workspace := t.TempDir()
	sessionID, err := s.st.CreateSession(context.Background(), "upload", workspace, "model")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	body := bytes.NewReader(make([]byte, maxUploadBytes+2))
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/uploads?sessionID="+sessionID, body)
	req.ContentLength = -1 // force a streamed body so only the buffer limit applies
	req.Header.Set("Authorization", "Bearer root")
	req.Header.Set("X-Filename", "big.bin")
	req.Header.Set("Idempotency-Key", "upload-big")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized idempotent upload = %d, want 413", resp.StatusCode)
	}
}

// Web mode never serves the browser surface on a non-loopback --addr, even with
// --tailscale: remote browsers use the tailnet HTTPS listener only.
func TestServeRejectsNonLoopbackWebAddr(t *testing.T) {
	for _, args := range [][]string{
		{"--web", "--addr", "0.0.0.0:0"},
		{"--tailscale", "--addr", "0.0.0.0:0"},
	} {
		err := Serve(args)
		if err == nil || !strings.Contains(err.Error(), "loopback --addr") {
			t.Fatalf("Serve(%v) error = %v, want loopback --addr refusal", args, err)
		}
	}
}
