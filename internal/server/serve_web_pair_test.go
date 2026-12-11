package server

import (
	"bytes"
	"log"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPairingStore(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	newStore := func() *pairingStore {
		store := newPairingStore()
		store.now = func() time.Time { return now }
		return store
	}

	t.Run("single use", func(t *testing.T) {
		store := newStore()
		token, expires, err := store.Issue()
		if err != nil {
			t.Fatal(err)
		}
		if token == "" || !expires.After(now) {
			t.Fatalf("token=%q expires=%v", token, expires)
		}
		if !store.Consume(token) {
			t.Fatal("first consume failed")
		}
		if store.Consume(token) {
			t.Fatal("second consume succeeded")
		}
	})

	t.Run("expiry", func(t *testing.T) {
		store := newStore()
		token, _, err := store.Issue()
		if err != nil {
			t.Fatal(err)
		}
		now = now.Add(pairingTTL + time.Second)
		if store.Consume(token) {
			t.Fatal("expired token was accepted")
		}
	})

	t.Run("at most eight outstanding", func(t *testing.T) {
		store := newStore()
		first := ""
		for i := 0; i < pairingMax+1; i++ {
			token, _, err := store.Issue()
			if err != nil {
				t.Fatal(err)
			}
			if i == 0 {
				first = token
			}
		}
		if store.Len() != pairingMax {
			t.Fatalf("outstanding tokens = %d, want %d", store.Len(), pairingMax)
		}
		if store.Consume(first) {
			t.Fatal("oldest token was not dropped")
		}
	})
}

func TestPairingFlow(t *testing.T) {
	s, ts := newWebTestServer(t)
	token, _, err := s.pairings.Issue()
	if err != nil {
		t.Fatal(err)
	}

	// A GET must not consume the token: link previews and prefetchers must not
	// burn it.
	resp := doRequest(t, http.MethodGet, ts.URL+"/?pair="+token, "", nil)
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pair page = %d, want 200", resp.StatusCode)
	}
	if !strings.Contains(body, "Certificate Transparency") {
		t.Fatalf("pair page missing the notice: %q", body)
	}
	if s.pairings.Len() != 1 {
		t.Fatalf("outstanding tokens after GET = %d, want 1", s.pairings.Len())
	}

	first := doRequest(t, http.MethodPost, ts.URL+"/desktop-api/pair", `{"token":"`+token+`"}`, map[string]string{
		"Content-Type": "application/json",
		"Origin":       ts.URL,
	})
	first.Body.Close()
	if first.StatusCode != http.StatusNoContent {
		t.Fatalf("pair login = %d, want 204", first.StatusCode)
	}
	if cookie := sessionCookieFrom(first); cookie == nil || cookie.Value == "" {
		t.Fatal("pair login did not set a session cookie")
	}
	if s.pairings.Len() != 0 {
		t.Fatalf("outstanding tokens after use = %d, want 0", s.pairings.Len())
	}

	second := doRequest(t, http.MethodPost, ts.URL+"/desktop-api/pair", `{"token":"`+token+`"}`, map[string]string{
		"Content-Type": "application/json",
		"Origin":       ts.URL,
	})
	second.Body.Close()
	if second.StatusCode != http.StatusUnauthorized {
		t.Fatalf("second pair attempt = %d, want 401", second.StatusCode)
	}
}

func TestPairingIssueResponseIsNotCaptured(t *testing.T) {
	s, ts := newWebTestServer(t)
	s.diag.mu.Lock()
	s.diag.enabled = true
	s.diag.mu.Unlock()

	resp := doRequest(t, http.MethodPost, ts.URL+"/api/v1/web/pairings", "", map[string]string{
		"Authorization": "Bearer root",
	})
	payload := decodeJSON[struct {
		URL string `json:"url"`
	}](t, resp)
	if !strings.HasPrefix(payload.URL, s.web.baseURL+"/?pair=") {
		t.Fatalf("pairing URL = %q", payload.URL)
	}
	token := strings.TrimPrefix(payload.URL, s.web.baseURL+"/?pair=")
	if token == "" || token == payload.URL {
		t.Fatal("pairing URL did not contain a token")
	}

	s.diag.mu.Lock()
	entries := append([]diagnosticEntry(nil), s.diag.entries...)
	s.diag.mu.Unlock()
	for _, entry := range entries {
		for _, text := range []string{entry.Message, entry.RequestBody, entry.ResponseBody, entry.Path} {
			if strings.Contains(text, token) {
				t.Fatalf("pairing token appeared in the diagnostics buffer: %+v", entry)
			}
		}
	}
}

func TestPairingTokenIsNeverLoggedOrCaptured(t *testing.T) {
	s, ts := newWebTestServer(t)

	var logOutput bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logOutput)
	defer log.SetOutput(previous)

	s.diag.mu.Lock()
	s.diag.enabled = true
	s.diag.mu.Unlock()

	token, _, err := s.pairings.Issue()
	if err != nil {
		t.Fatal(err)
	}
	resp := doRequest(t, http.MethodGet, ts.URL+"/?pair="+token, "", nil)
	resp.Body.Close()
	resp = doRequest(t, http.MethodPost, ts.URL+"/desktop-api/pair", `{"token":"`+token+`"}`, map[string]string{
		"Content-Type": "application/json",
		"Origin":       ts.URL,
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("pair login = %d, want 204", resp.StatusCode)
	}

	if strings.Contains(logOutput.String(), token) {
		t.Fatal("pairing token appeared in log output")
	}
	s.diag.mu.Lock()
	entries := append([]diagnosticEntry(nil), s.diag.entries...)
	s.diag.mu.Unlock()
	for _, entry := range entries {
		for _, text := range []string{entry.Message, entry.RequestBody, entry.ResponseBody, entry.Path} {
			if strings.Contains(text, token) {
				t.Fatalf("pairing token appeared in the diagnostics buffer: %+v", entry)
			}
		}
	}
}
