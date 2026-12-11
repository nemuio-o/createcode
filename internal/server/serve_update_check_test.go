package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestUpdateCheckEndpoint(t *testing.T) {
	isolateHomeDir(t)
	origVersion := version
	origRepo := updateRepo
	defer func() {
		version = origVersion
		updateRepo = origRepo
	}()
	version = "0.0.3"
	updateRepo = ""

	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	t.Setenv("CREATECODE_UPDATE_URL", "")
	res, err := http.Get(ts.URL + "/api/v1/update")
	if err != nil {
		t.Fatal(err)
	}
	var unconfigured struct {
		Configured bool   `json:"configured"`
		Current    string `json:"current"`
	}
	if err := json.NewDecoder(res.Body).Decode(&unconfigured); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK || unconfigured.Configured || unconfigured.Current != "0.0.3" {
		t.Fatalf("status = %d, body = %+v", res.StatusCode, unconfigured)
	}

	manifest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"version":"0.1.0","notes":"notes"}`)
	}))
	defer manifest.Close()
	t.Setenv("CREATECODE_UPDATE_URL", manifest.URL)

	res, err = http.Get(ts.URL + "/api/v1/update")
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Configured      bool `json:"configured"`
		UpdateAvailable bool `json:"updateAvailable"`
		Cached          bool `json:"cached"`
		Manifest        struct {
			Notes string `json:"notes"`
		} `json:"manifest"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK || !out.Configured || !out.UpdateAvailable || out.Cached || out.Manifest.Notes != "notes" {
		t.Fatalf("status = %d, body = %+v", res.StatusCode, out)
	}

	req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/update", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, want 405", res.StatusCode)
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer failing.Close()
	t.Setenv("CREATECODE_UPDATE_URL", failing.URL)
	res, err = http.Get(ts.URL + "/api/v1/update")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusBadGateway || !strings.HasPrefix(res.Header.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("status = %d, content-type = %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
}

func TestUpdateCheckEndpointRequiresReadScope(t *testing.T) {
	isolateHomeDir(t)
	t.Setenv("CREATECODE_UPDATE_URL", "")
	origRepo := updateRepo
	updateRepo = ""
	defer func() { updateRepo = origRepo }()
	s := newTestServer(t, 2, time.Second)
	s.token = "root-token"
	for _, token := range []struct{ subject, token, scopes string }{
		{"reader", "read-token", "read"},
		{"writer", "write-token", "write"},
	} {
		if err := s.st.SeedAPIToken(t.Context(), token.subject, token.scopes, hashToken(token.token)); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	get := func(token string) int {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL+"/api/v1/update", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := get("read-token"); code != http.StatusOK {
		t.Fatalf("read token = %d, want 200", code)
	}
	if code := get("write-token"); code != http.StatusForbidden {
		t.Fatalf("write token = %d, want 403", code)
	}
	if code := get("nope"); code != http.StatusUnauthorized {
		t.Fatalf("unknown token = %d, want 401", code)
	}
}
