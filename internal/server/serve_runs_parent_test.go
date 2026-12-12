package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRunsFilterByParent(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	parent, _, err := s.ledger.Begin(ctx, "ses_parent")
	if err != nil {
		t.Fatal(err)
	}
	child, _, err := s.ledger.BeginChild(ctx, "ses_parent", parent)
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := s.ledger.Begin(ctx, "ses_other")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	type runItem struct {
		ID          string `json:"ID"`
		ParentRunID string `json:"ParentRunID"`
	}
	get := func(query string) []runItem {
		t.Helper()
		resp, err := http.Get(ts.URL + "/api/v1/runs" + query)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d", resp.StatusCode)
		}
		var page struct {
			Items []runItem `json:"items"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
			t.Fatal(err)
		}
		return page.Items
	}

	kids := get("?parent=" + urlQuery(parent))
	if len(kids) != 1 || kids[0].ID != child || kids[0].ParentRunID != parent {
		t.Fatalf("children = %+v, want only %s", kids, child)
	}
	all := get("")
	if len(all) < 3 {
		t.Fatalf("unfiltered runs = %+v, want parent, child and other", all)
	}
	found := map[string]bool{}
	for _, item := range all {
		found[item.ID] = true
	}
	if !found[parent] || !found[child] || !found[other] {
		t.Fatalf("unfiltered runs missing an id: %+v", all)
	}
}
