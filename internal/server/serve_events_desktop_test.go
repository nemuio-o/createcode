package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The desktop event bridge must forward Last-Event-ID so a resumed client only
// receives events it has not seen yet.
func TestDesktopEventsForwardsLastEventID(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	for i := 1; i <= 3; i++ {
		s.emitSession("s1", "step", map[string]int{"n": i})
	}
	id, _, err := s.sessions.Mint(operatorAuthInfo(), "token", listenerLoopback, "")
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8090/desktop-api/events?session=s1", nil)
	req = req.WithContext(ctx)
	req.Header.Set("Last-Event-ID", "1")
	req.AddCookie(&http.Cookie{Name: webSessionCookiePlain, Value: id})
	rec := httptest.NewRecorder()

	done := make(chan struct{})
	go func() {
		s.desktopEvents(rec, req, s.handler())
		close(done)
	}()
	time.Sleep(200 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("event stream did not stop")
	}

	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %q", rec.Code, body)
	}
	if strings.Contains(body, "id: 1\nevent: step") {
		t.Fatalf("stream replayed an event the client already had: %q", body)
	}
	for _, want := range []string{"id: 2\nevent: step", "id: 3\nevent: step", "retry: 3000"} {
		if !strings.Contains(body, want) {
			t.Fatalf("stream missing %q: %q", want, body)
		}
	}
}

// A revived browser stream carries ?since=, and the browser's own retry of it
// carries Last-Event-ID as well; the stream resumes from the larger cursor.
func TestEventsResumeFromLargerOfSinceAndLastEventID(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	for i := 1; i <= 4; i++ {
		s.emitSession("s1", "step", map[string]int{"n": i})
	}
	id, _, err := s.sessions.Mint(operatorAuthInfo(), "token", listenerLoopback, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ since, last, firstWanted, firstUnwanted string }{
		{since: "1", last: "3", firstWanted: "id: 4\n", firstUnwanted: "id: 2\n"},
		{since: "3", last: "1", firstWanted: "id: 4\n", firstUnwanted: "id: 2\n"},
	} {
		ctx, cancel := context.WithCancel(context.Background())
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8090/desktop-api/events?session=s1&since="+tc.since, nil).WithContext(ctx)
		req.Header.Set("Last-Event-ID", tc.last)
		req.AddCookie(&http.Cookie{Name: webSessionCookiePlain, Value: id})
		rec := httptest.NewRecorder()
		done := make(chan struct{})
		go func() { s.desktopEvents(rec, req, s.handler()); close(done) }()
		time.Sleep(200 * time.Millisecond)
		cancel()
		<-done
		body := rec.Body.String()
		if !strings.Contains(body, tc.firstWanted) || strings.Contains(body, tc.firstUnwanted) {
			t.Fatalf("since=%s Last-Event-ID=%s: stream = %q", tc.since, tc.last, body)
		}
	}
}

// Requests forwarded by /desktop-api/request keep the TLS state, so a push
// subscription made on the tailnet stores an https origin for its links.
func TestDesktopRequestKeepsTLSOrigin(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	var seen string
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = requestOrigin(r)
		w.WriteHeader(http.StatusNoContent)
	})
	req := httptest.NewRequest(http.MethodPost, "https://createcode.example.ts.net/desktop-api/request", strings.NewReader(`{"method":"GET","path":"/api/v1/status"}`))
	req.Header.Set("Origin", "https://createcode.example.ts.net")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	rec := httptest.NewRecorder()
	s.desktopRequest(rec, req, api)
	if seen != "https://createcode.example.ts.net" {
		t.Fatalf("internal request origin = %q (status %d, body %q)", seen, rec.Code, rec.Body.String())
	}
}
