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

func TestSessionMessagesEndpointReturnsMeta(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.st.CreateSession(ctx, "t", "", "")
	if err != nil {
		t.Fatal(err)
	}
	code := 3
	if err := s.st.AppendMessages(ctx, id, []provider.Message{
		{Role: provider.RoleUser, Content: "ask"},
		{Role: provider.RoleAssistant, Content: "partial", Meta: &provider.MessageMeta{
			FinishReason: "length",
			Uncertain:    []provider.UncertainReason{{Code: "truncated"}},
		}},
		{Role: provider.RoleTool, Content: "boom", Meta: &provider.MessageMeta{IsError: true, ExitCode: &code}},
	}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/sessions/" + id + "/messages")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body struct {
		Items []struct {
			Seq  int
			Meta *provider.MessageMeta
		} `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if len(body.Items) != 3 {
		t.Fatalf("items = %d, want 3", len(body.Items))
	}
	if body.Items[1].Meta == nil || body.Items[1].Meta.FinishReason != "length" ||
		len(body.Items[1].Meta.Uncertain) != 1 || body.Items[1].Meta.Uncertain[0].Code != "truncated" {
		t.Fatalf("assistant meta = %+v", body.Items[1].Meta)
	}
	if body.Items[2].Meta == nil || body.Items[2].Meta.ExitCode == nil || *body.Items[2].Meta.ExitCode != 3 {
		t.Fatalf("tool meta = %+v", body.Items[2].Meta)
	}
	if body.Items[0].Meta != nil {
		t.Fatalf("user meta = %+v, want nil (omitted)", body.Items[0].Meta)
	}
}
