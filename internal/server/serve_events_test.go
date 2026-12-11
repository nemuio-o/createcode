package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/core"
)

// readUntil reads SSE lines until want appears or the deadline passes.
func readUntil(t *testing.T, r *http.Request) string {
	t.Helper()
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(resp.Body)
	lines := make(chan string, 1)
	go func() {
		var sb strings.Builder
		for sc.Scan() {
			sb.WriteString(sc.Text())
			sb.WriteByte('\n')
		}
		lines <- sb.String()
	}()
	select {
	case body := <-lines:
		return body
	case <-time.After(2 * time.Second):
		resp.Body.Close()
		return ""
	}
}

func TestEventsReplay(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.bus.Publish("hello", json.RawMessage(`{"x":1}`))
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/events?since=0", nil)
	go func() {
		time.Sleep(200 * time.Millisecond)
		cancel() // stop the stream once replay has been written
	}()
	body := readUntil(t, req)
	if !strings.Contains(body, "id: 1") || !strings.Contains(body, "event: hello") || !strings.Contains(body, `{"x":1}`) {
		t.Fatalf("stream body = %q", body)
	}
}

func TestEventsReplayFromDBOnGap(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.bus = core.NewEventBus(1) // tiny bus forces a gap
	for i := 0; i < 3; i++ {
		s.emit("x", map[string]int{"i": i}) // persisted; bus keeps only the last
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/events?since=0", nil)
	go func() {
		time.Sleep(200 * time.Millisecond)
		cancel()
	}()
	body := readUntil(t, req)
	if got := strings.Count(body, "event: x"); got != 3 {
		t.Fatalf("replayed events = %d, want 3; body=%q", got, body)
	}
}

func TestEventsSessionFilter(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.emitSession("s1", "x", map[string]string{"k": "1"})
	s.emitSession("s2", "y", map[string]string{"k": "2"})
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/events?session=s1", nil)
	go func() {
		time.Sleep(200 * time.Millisecond)
		cancel()
	}()
	body := readUntil(t, req)
	if !strings.Contains(body, "event: x") || strings.Contains(body, "event: y") {
		t.Fatalf("filtered stream = %q", body)
	}
}

func TestEventsResyncOnGap(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.bus = core.NewEventBus(2)
	for i := 0; i < 5; i++ {
		s.bus.Publish("x", nil)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/events?since=1", nil)
	go func() {
		time.Sleep(200 * time.Millisecond)
		cancel()
	}()
	body := readUntil(t, req)
	if !strings.Contains(body, "event: resync") {
		t.Fatalf("expected a resync event, got %q", body)
	}
}

func TestWriteSSESanitizesEventPayload(t *testing.T) {
	var b bytes.Buffer
	writeSSE(&b, core.Event{ID: 7, Type: "tool", Data: json.RawMessage(`{"content":"a\u0000b\u001b[31mred"}`)})

	var payload struct {
		Content string `json:"content"`
	}
	for _, line := range strings.Split(b.String(), "\n") {
		if strings.HasPrefix(line, "data: ") {
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &payload); err != nil {
				t.Fatalf("invalid SSE JSON: %v", err)
			}
		}
	}
	if strings.ContainsRune(payload.Content, 0) || strings.ContainsRune(payload.Content, 0x1b) {
		t.Fatalf("control bytes reached the stream: %q", payload.Content)
	}
	if !strings.Contains(payload.Content, "[sanitized: ") {
		t.Fatalf("missing sanitize marker: %q", payload.Content)
	}
}
