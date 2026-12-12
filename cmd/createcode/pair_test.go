package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRequestPairing(t *testing.T) {
	var gotAuth, gotIdempotency string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/web/pairings" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		gotAuth = r.Header.Get("Authorization")
		gotIdempotency = r.Header.Get("Idempotency-Key")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"url":"https://createcode.tailnet.ts.net/?pair=abc","expiresAt":1700000000000}`)
	}))
	defer ts.Close()

	pairingURL, expires, err := requestPairing(context.Background(), ts.URL, "secret-token")
	if err != nil {
		t.Fatalf("requestPairing: %v", err)
	}
	if pairingURL != "https://createcode.tailnet.ts.net/?pair=abc" {
		t.Fatalf("url = %q", pairingURL)
	}
	if !expires.Equal(time.UnixMilli(1700000000000)) {
		t.Fatalf("expires = %s", expires)
	}
	if gotAuth != "Bearer secret-token" {
		t.Fatalf("Authorization = %q", gotAuth)
	}
	if gotIdempotency == "" {
		t.Fatal("Idempotency-Key was not sent")
	}
}

func TestRequestPairingReportsServerError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"title":"operator required","detail":"pairing links can only be issued by the operator"}`)
	}))
	defer ts.Close()

	_, _, err := requestPairing(context.Background(), ts.URL, "token")
	if err == nil {
		t.Fatal("expected an error")
	}
}

func TestPairBaseURL(t *testing.T) {
	cases := []struct {
		addr    string
		want    string
		wantErr bool
	}{
		{"127.0.0.1:8090", "http://127.0.0.1:8090", false},
		{"http://127.0.0.1:8090/", "http://127.0.0.1:8090", false},
		{"https://createcode.tailnet.ts.net", "https://createcode.tailnet.ts.net", false},
		{"", "", true},
		{"ftp://host", "", true},
		{"http://", "", true},
	}
	for _, tc := range cases {
		got, err := pairBaseURL(tc.addr)
		if tc.wantErr {
			if err == nil {
				t.Errorf("addr %q: expected error, got %q", tc.addr, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("addr %q: %v", tc.addr, err)
			continue
		}
		if got != tc.want {
			t.Errorf("addr %q = %q, want %q", tc.addr, got, tc.want)
		}
	}
}
