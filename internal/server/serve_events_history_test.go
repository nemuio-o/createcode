package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestEventsHistoryEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	for _, typ := range []string{"a", "b"} {
		if _, err := s.st.AppendEvent(ctx, "", typ, `{}`); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/events/history")
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil || len(page.Items) != 2 {
		t.Fatalf("history = %+v, err = %v", page.Items, err)
	}
	resp.Body.Close()

	// since=1 returns only the second event.
	resp, err = http.Get(ts.URL + "/api/v1/events/history?since=1")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil || len(page.Items) != 1 {
		t.Fatalf("since history = %+v, err = %v", page.Items, err)
	}
	resp.Body.Close()
}
