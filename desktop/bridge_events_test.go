package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestReadServerEventsParsesIDsAndMultilineData(t *testing.T) {
	lastID := "4"
	var events []serverEvent
	err := readServerEvents(strings.NewReader(": keepalive\nid: 5\nevent: cancel\ndata: {\ndata: \"run\":\"r1\"}\n\nid: 6\n\n"), &lastID, func(event serverEvent) {
		events = append(events, event)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0] != (serverEvent{ID: "5", Type: "cancel", Data: "{\n\"run\":\"r1\"}"}) {
		t.Fatalf("parsed events = %#v", events)
	}
	if lastID != "6" {
		t.Fatalf("last event ID = %q, want 6", lastID)
	}
}

func TestNativeEventRelayReplaysAfterLastEventID(t *testing.T) {
	const token = "synthetic-native-event-token"
	var calls atomic.Int32
	cursorReceived := make(chan string, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
		}
		call := calls.Add(1)
		if call == 1 {
			if got := r.Header.Get("Last-Event-ID"); got != "" {
				t.Errorf("initial cursor = %q, want empty", got)
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprint(w, "id: 1\nevent: cancel\ndata: {\"session\":\"s1\"}\n\n")
			w.(http.Flusher).Flush()
			return // Simulate a dropped SSE connection after the first event.
		} else {
			cursorReceived <- r.Header.Get("Last-Event-ID")
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
		}
		<-r.Context().Done()
	}))
	defer upstream.Close()

	b := newBridge(upstream.URL, token)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	eventReceived := make(chan serverEvent, 1)
	go func() {
		defer close(done)
		b.relayNativeEvents(ctx, func(kind string, fields map[string]string) {
			if kind == "event" {
				eventReceived <- serverEvent{ID: fields["id"], Type: fields["type"], Data: fields["data"]}
			}
		})
	}()

	select {
	case event := <-eventReceived:
		if event != (serverEvent{ID: "1", Type: "cancel", Data: `{"session":"s1"}`}) {
			t.Fatalf("forwarded event = %#v", event)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("native relay did not forward the first event")
	}
	select {
	case cursor := <-cursorReceived:
		if cursor != "1" {
			t.Fatalf("reconnect cursor = %q, want 1", cursor)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("native relay did not reconnect")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("native relay did not stop after cancellation")
	}
}

func TestNativeEventRelaySwitchesServerDuringOpenStream(t *testing.T) {
	const token = "synthetic-native-switch-token"
	oldStreamClosed := make(chan struct{})
	oldStreamStarted := make(chan struct{})
	oldUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, "id: 9\nevent: message\ndata: {}\n\n")
		w.(http.Flusher).Flush()
		close(oldStreamStarted)
		<-r.Context().Done()
		close(oldStreamClosed)
	}))
	defer oldUpstream.Close()

	newCursor := make(chan string, 1)
	newUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		newCursor <- r.Header.Get("Last-Event-ID")
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer newUpstream.Close()

	b := newBridge(oldUpstream.URL, token)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		b.relayNativeEvents(ctx, func(string, map[string]string) {})
	}()

	select {
	case <-oldStreamStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("relay did not connect to old server")
	}
	b.mu.Lock()
	b.baseURL = newUpstream.URL
	b.resetNativeEventsLocked()
	b.mu.Unlock()

	select {
	case <-oldStreamClosed:
	case <-time.After(2 * time.Second):
		t.Fatal("old SSE request remained open after server change")
	}
	select {
	case cursor := <-newCursor:
		if cursor != "" {
			t.Fatalf("new server received stale cursor %q", cursor)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("relay did not connect to new server")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("native relay did not stop after cancellation")
	}
}
