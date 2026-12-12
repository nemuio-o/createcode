package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/session"
)

func TestServeSessionsSearch(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.st.CreateSession(ctx, "serve search", "/repo", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.AppendMessages(ctx, id, []provider.Message{{Role: provider.RoleAssistant, Content: "serve needle"}}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	s.handleSessionsSearch(rec, httptest.NewRequest(http.MethodGet, "/api/v1/sessions/search?q=needle", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var out struct {
		Items []session.SessionSearchHit `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 1 || out.Items[0].SessionID != id || out.Items[0].Role != "assistant" {
		t.Fatalf("items = %+v", out.Items)
	}

	rec = httptest.NewRecorder()
	s.handleSessionsSearch(rec, httptest.NewRequest(http.MethodGet, "/api/v1/sessions/search?q=", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty q status = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	s.handleSessionsSearch(rec, httptest.NewRequest(http.MethodPost, "/api/v1/sessions/search?q=x", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("post status = %d", rec.Code)
	}
}
