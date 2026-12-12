package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSessionModelEndpoint(t *testing.T) {
	dir := t.TempDir()
	s := newTestServer(t, 2, time.Second)
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(dir, "missing-config"))
	t.Setenv("CREATECODE_MODEL", "")
	id, err := s.st.CreateSession(context.Background(), "model", dir, "session/model")
	if err != nil {
		t.Fatal(err)
	}
	handler := s.handler()
	request := func(method, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/v1/sessions/"+id+"/model", strings.NewReader(body))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	rec := request(http.MethodGet, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET = %d: %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Model  string `json:"model"`
		Source string `json:"source"`
		Stored string `json:"stored"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Model != "session/model" || got.Source != "session" || got.Stored != "session/model" {
		t.Fatalf("GET response = %+v", got)
	}

	if rec := request(http.MethodPut, `{"model":"bad model"}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("malformed PUT = %d, want 422: %s", rec.Code, rec.Body.String())
	}
	if rec := request(http.MethodPut, `{"model":""}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty PUT = %d, want 422: %s", rec.Code, rec.Body.String())
	}
	if rec := request(http.MethodPut, `{"model":"provider/model-2"}`); rec.Code != http.StatusOK {
		t.Fatalf("PUT = %d: %s", rec.Code, rec.Body.String())
	}
	stored, err := s.st.GetSession(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Model != "provider/model-2" {
		t.Fatalf("stored model = %q", stored.Model)
	}
	if rec := request(http.MethodPut, `{"model":"V4 Flash"}`); rec.Code != http.StatusOK {
		t.Fatalf("catalog-name PUT = %d: %s", rec.Code, rec.Body.String())
	}
	stored, err = s.st.GetSession(context.Background(), id)
	if err != nil || stored.Model != "deepseek/deepseek-v4-flash" {
		t.Fatalf("catalog stored model = %+v err=%v", stored, err)
	}
	if rec := request(http.MethodPost, `{}`); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST = %d, want 405", rec.Code)
	}
}
