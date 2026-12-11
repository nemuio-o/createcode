package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestVerifyEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	id, err := s.st.CreateSession(context.Background(), "t", "", "")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	post := func(body string) *http.Response {
		resp, err := http.Post(ts.URL+"/api/v1/sessions/"+id+"/verify", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	resp := post(`{"cwd":` + jsonString(dir) + `,"command":"echo hi"}`)
	var ok struct {
		IsError bool   `json:"isError"`
		Output  string `json:"output"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&ok); err != nil || ok.IsError || !strings.Contains(ok.Output, "hi") {
		t.Fatalf("verify ok = %+v, err = %v", ok, err)
	}
	resp.Body.Close()

	resp = post(`{"cwd":` + jsonString(dir) + `,"command":"exit 1"}`)
	var bad struct {
		IsError bool `json:"isError"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&bad); err != nil || !bad.IsError {
		t.Fatalf("verify fail = %+v, err = %v", bad, err)
	}
	resp.Body.Close()

	resp = post(`{"command":""}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty command = %d, want 400", resp.StatusCode)
	}
}
