package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/core"
)

func TestMessageAppendPublishesCommittedSessionInvalidation(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	id, err := s.st.CreateSession(t.Context(), "synthetic", "", "")
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.st.CreateSession(t.Context(), "other synthetic", "", "")
	if err != nil {
		t.Fatal(err)
	}
	sub, err := s.bus.SubscribeFiltered(id, s.bus.LastID())
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	otherSub, err := s.bus.SubscribeFiltered(other, s.bus.LastID())
	if err != nil {
		t.Fatal(err)
	}
	defer otherSub.Close()
	handler := s.handler()
	post := func(key, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/"+id+"/messages", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	body := `{"messages":[{"role":"user","content":"synthetic private body"},{"role":"assistant","content":"synthetic reply"}]}`
	if w := post("append-once", body); w.Code != http.StatusCreated {
		t.Fatalf("append: %d %s", w.Code, w.Body.String())
	}
	var event core.Event
	select {
	case event = <-sub.Events():
	case <-time.After(time.Second):
		t.Fatal("committed append did not notify the displayed session")
	}
	if event.Type != "message" || event.Session != id {
		t.Fatalf("event = %+v", event)
	}
	var payload struct {
		Session  string `json:"session"`
		Appended int    `json:"appended"`
	}
	if err := json.Unmarshal(event.Data, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Session != id || payload.Appended != 2 || strings.Contains(string(event.Data), "synthetic private body") {
		t.Fatalf("invalidation payload = %s", event.Data)
	}
	messages, err := s.st.Messages(t.Context(), id)
	if err != nil || len(messages) != 2 {
		t.Fatalf("event arrived before commit: messages=%d err=%v", len(messages), err)
	}
	if w := post("append-once", body); w.Code != http.StatusCreated || w.Header().Get("Idempotent-Replay") != "true" {
		t.Fatalf("replay: %d %s", w.Code, w.Body.String())
	}
	if w := post("invalid-append", `{"messages":[{"role":"user","content":" "}]}`); w.Code != http.StatusBadRequest {
		t.Fatalf("invalid append: %d", w.Code)
	}
	messages, err = s.st.Messages(t.Context(), id)
	if err != nil || len(messages) != 2 {
		t.Fatalf("replay or rejected append changed snapshot: messages=%d err=%v", len(messages), err)
	}
	select {
	case unexpected := <-sub.Events():
		t.Fatalf("replay or failed append emitted %+v", unexpected)
	default:
	}
	select {
	case unexpected := <-otherSub.Events():
		t.Fatalf("cross-session delivery: %+v", unexpected)
	default:
	}
	rows, err := s.st.EventsSince(context.Background(), id, event.ID-1, 10)
	if err != nil || len(rows) != 1 || rows[0].ID != event.ID || rows[0].Type != "message" {
		t.Fatalf("durable replay rows=%+v err=%v", rows, err)
	}
	replay, err := s.bus.SubscribeFiltered(id, event.ID-1)
	if err != nil {
		t.Fatal(err)
	}
	defer replay.Close()
	select {
	case got := <-replay.Events():
		if got.ID != event.ID {
			t.Fatalf("replay event = %+v", got)
		}
	default:
		t.Fatal("reconnect cursor did not replay message invalidation")
	}
}
