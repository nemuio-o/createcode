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

func TestMemorySuggestionsFromSession(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.st.CreateProjectSession(ctx, "prefs", t.TempDir(), "model")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.AppendMessages(ctx, id, []provider.Message{
		{Role: provider.RoleUser, Content: "Please always use tabs for Go files."},
		{Role: provider.RoleAssistant, Content: "Understood."},
		{Role: provider.RoleUser, Content: "Never commit secrets."},
		{Role: provider.RoleUser, Content: "hello there"},
		{Role: provider.RoleUser, Content: "remember to run gofmt"},
	}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/sessions/" + id + "/memory-suggestions")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var out struct {
		Items []memorySuggestion `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if len(out.Items) == 0 || len(out.Items) > 5 {
		t.Fatalf("items = %+v, want 1..5", out.Items)
	}
	texts := map[string]int{}
	for _, item := range out.Items {
		if item.Seq < 0 || item.Text == "" {
			t.Fatalf("bad suggestion: %+v", item)
		}
		texts[item.Text] = item.Seq
	}
	if _, ok := texts["Never commit secrets"]; !ok {
		t.Fatalf("missing explicit never suggestion: %+v", out.Items)
	}
	if _, ok := texts["hello there"]; ok {
		t.Fatalf("non-preference included: %+v", out.Items)
	}

	resp2, _ := http.Get(ts.URL + "/api/v1/sessions/missing/memory-suggestions")
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusNotFound {
		t.Fatalf("missing session = %d, want 404", resp2.StatusCode)
	}
}

func TestMemorySuggestionsRepeatedCorrection(t *testing.T) {
	messages := []session.StoredMessage{
		{Seq: 1, Message: provider.Message{Role: provider.RoleUser, Content: "use two spaces please"}},
		{Seq: 2, Message: provider.Message{Role: provider.RoleUser, Content: "use two spaces please"}},
	}
	got := memorySuggestionsFrom(messages)
	if len(got) != 1 || got[0].Text != "use two spaces please" || got[0].Seq != 2 {
		t.Fatalf("repeated suggestion = %+v", got)
	}
}
