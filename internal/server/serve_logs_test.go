package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
)

func TestSessionLogsUsageStorageEndpoints(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.st.CreateSession(ctx, "t", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.AppendMessages(ctx, id, []provider.Message{{Role: provider.RoleUser, Content: "hello"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.st.AddUsage(ctx, id, 3, 4); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	// messages
	resp, err := http.Get(ts.URL + "/api/v1/sessions/" + id + "/messages")
	if err != nil {
		t.Fatal(err)
	}
	var msgs struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&msgs); err != nil || len(msgs.Items) != 1 {
		t.Fatalf("messages = %+v, err = %v", msgs.Items, err)
	}
	resp.Body.Close()

	// usage
	resp, err = http.Get(ts.URL + "/api/v1/sessions/" + id + "/usage")
	if err != nil {
		t.Fatal(err)
	}
	var usage struct {
		In  int `json:"tokensIn"`
		Out int `json:"tokensOut"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&usage); err != nil || usage.In != 3 || usage.Out != 4 {
		t.Fatalf("usage = %+v, err = %v", usage, err)
	}
	resp.Body.Close()

	// storage
	resp, err = http.Get(ts.URL + "/api/v1/storage")
	if err != nil {
		t.Fatal(err)
	}
	var store map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&store); err != nil || store["sessions"] == nil {
		t.Fatalf("storage = %+v, err = %v", store, err)
	}
	resp.Body.Close()
}
