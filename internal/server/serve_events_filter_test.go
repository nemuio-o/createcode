package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestEventsHistoryFiltersByTypeAndRunID(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	for _, event := range []struct {
		typ, payload string
	}{
		{"alpha", `{"runID":"run-1"}`},
		{"beta", `{"runID":"run-2"}`},
		{"alpha", `{"runID":"run-2"}`},
	} {
		if _, err := s.st.AppendEvent(ctx, "", event.typ, event.payload); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	get := func(query string) []map[string]any {
		t.Helper()
		resp, err := http.Get(ts.URL + "/api/v1/events/history" + query)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var page struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
			t.Fatal(err)
		}
		return page.Items
	}

	if got := get(""); len(got) != 3 {
		t.Fatalf("unfiltered items = %d, want 3", len(got))
	}
	if got := get("?type=alpha"); len(got) != 2 {
		t.Fatalf("type=alpha items = %d, want 2", len(got))
	}
	if got := get("?type=alpha,beta"); len(got) != 3 {
		t.Fatalf("comma-separated types = %d, want 3", len(got))
	}
	if got := get("?type=alpha&type=beta"); len(got) != 3 {
		t.Fatalf("repeated types = %d, want 3", len(got))
	}
	if got := get("?runID=run-2"); len(got) != 2 {
		t.Fatalf("runID=run-2 items = %d, want 2", len(got))
	}
	if got := get("?type=alpha&runID=run-2"); len(got) != 1 {
		t.Fatalf("combined filter items = %d, want 1", len(got))
	}
}

func TestParseEventTypeFilter(t *testing.T) {
	if got := parseEventTypeFilter(nil); got != nil {
		t.Fatalf("empty filter = %v, want nil", got)
	}
	got := parseEventTypeFilter([]string{"alpha, beta", "", "gamma"})
	for _, typ := range []string{"alpha", "beta", "gamma"} {
		if !got[typ] {
			t.Fatalf("filter %v is missing %q", got, typ)
		}
	}
}

func TestEventPayloadRunID(t *testing.T) {
	cases := map[string]string{
		`{"runID":"run-1"}`:  "run-1",
		`{"run_id":"run-2"}`: "run-2",
		`{"RunID":"run-3"}`:  "run-3",
		`{"status":"done"}`:  "",
		`not json`:           "",
	}
	for payload, want := range cases {
		if got := eventPayloadRunID(payload); got != want {
			t.Fatalf("eventPayloadRunID(%q) = %q, want %q", payload, got, want)
		}
	}
	if eventMatchesFilter("alpha", "run-1", "run-2", map[string]bool{"alpha": true}) {
		t.Fatal("a different run id must not match")
	}
}
