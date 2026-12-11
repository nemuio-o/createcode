package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

type approvalOriginTransport func(*http.Request) (*http.Response, error)

func (f approvalOriginTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func approvalOriginRequest(b *bridge, origin string, paths ...string) *httptest.ResponseRecorder {
	path := "/api/v1/approvals/A/allow"
	if len(paths) > 0 {
		path = paths[0]
	}
	input := map[string]any{"method": "POST", "path": path, "body": "{}"}
	if path == "/api/v1/approvals" {
		input["method"] = "GET"
	}
	if origin != "" {
		input["expectedOrigin"] = origin
	}
	body, _ := json.Marshal(input)
	r := httptest.NewRequest("POST", "/desktop-api/request", strings.NewReader(string(body)))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	b.handler(http.NotFoundHandler()).ServeHTTP(w, r)
	return w
}

func TestApprovalRequestEncodedPathRequiresOrigin(t *testing.T) {
	b := newBridge("http://127.0.0.1:4096", "")
	calls := 0
	b.client = &http.Client{Transport: approvalOriginTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})}
	for _, path := range []string{"/api/v1/approvals", "/api/v1/%61pprovals/A/allow", "/api/v1/approvals%2fA%2fallow"} {
		w := approvalOriginRequest(b, "", path)
		if w.Code != http.StatusConflict {
			t.Errorf("encoded approval path %q status=%d want409", path, w.Code)
		}
	}
	if calls != 0 {
		t.Fatalf("unbound encoded approval requests reached upstream %d times", calls)
	}
}

func TestApprovalRequestOriginBinding(t *testing.T) {
	for _, tc := range []struct {
		name, base, expected string
		status               int
	}{
		{"missing", "http://[::1]:4096", "", http.StatusConflict},
		{"same", "http://[::1]:4096", "http://[::1]:4096", http.StatusOK},
		{"IPv6-equivalent", "http://[0:0:0:0:0:0:0:1]:4096", "http://[::1]:4096", http.StatusOK},
		{"default-port", "http://127.0.0.1:80", "http://127.0.0.1", http.StatusOK},
		{"different-host", "http://[::1]:4096", "http://[::2]:4096", http.StatusConflict},
		{"different-port", "http://[::1]:4096", "http://[::1]:4097", http.StatusConflict},
		{"different-scheme", "http://[::1]:4096", "https://[::1]:4096", http.StatusConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newBridge(tc.base, "")
			calls := 0
			b.client = &http.Client{Transport: approvalOriginTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("{}"))}, nil
			})}
			w := approvalOriginRequest(b, tc.expected)
			if w.Code != tc.status {
				t.Fatalf("status=%d body=%s want %d", w.Code, w.Body.String(), tc.status)
			}
			wantCalls := 0
			if tc.status == http.StatusOK {
				wantCalls = 1
			}
			if calls != wantCalls {
				t.Fatalf("upstream calls=%d want %d", calls, wantCalls)
			}
		})
	}
}

type heldApprovalConnectionWriter struct {
	*httptest.ResponseRecorder
	committed chan struct{}
	release   <-chan struct{}
}

func (w *heldApprovalConnectionWriter) WriteHeader(status int) {
	close(w.committed)
	<-w.release
	w.ResponseRecorder.WriteHeader(status)
}

func TestApprovalRequestRejectsStaleUIAfterBridgeConnectionCommit(t *testing.T) {
	var posts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts.Add(1)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	b := newBridge("http://127.0.0.1:4096", "")
	release := make(chan struct{})
	w := &heldApprovalConnectionWriter{ResponseRecorder: httptest.NewRecorder(), committed: make(chan struct{}), release: release}
	done := make(chan struct{})
	body, _ := json.Marshal(map[string]string{"baseURL": server.URL, "token": ""})
	r := httptest.NewRequest("PUT", "/desktop-api/connection", strings.NewReader(string(body)))
	r.Header.Set("Content-Type", "application/json")
	go func() { defer close(done); b.handler(http.NotFoundHandler()).ServeHTTP(w, r) }()
	defer func() { close(release); <-done }()
	<-w.committed // b.baseURL is B, but the frontend has not received the PUT response.
	for _, expected := range []string{"", "http://127.0.0.1:4096"} {
		response := approvalOriginRequest(b, expected)
		if response.Code != http.StatusConflict {
			t.Errorf("stale request status=%d body=%s want409", response.Code, response.Body.String())
		}
	}
	if posts.Load() != 0 {
		t.Fatalf("stale A UI dispatched %d POSTs to B, want0", posts.Load())
	}
}
