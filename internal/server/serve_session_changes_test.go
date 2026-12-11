package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/checkpoint"
)

func TestSessionChangesEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.st.CreateSession(ctx, "t", "", "")
	if err != nil {
		t.Fatal(err)
	}
	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	if err := cp.Save(ctx, id, "a.txt", true, []byte("old")); err != nil {
		t.Fatal(err)
	}
	if err := cp.Save(ctx, id, "b.txt", false, nil); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/sessions/" + id + "/changes")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var page struct {
		Items []string `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil || len(page.Items) != 2 {
		t.Fatalf("changes = %+v, err = %v", page.Items, err)
	}
}
