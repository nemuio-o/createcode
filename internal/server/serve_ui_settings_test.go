package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/session"
)

func TestUISettingsHTTPPreconditions(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	recorder := httptest.NewRecorder()
	s.handleUISettings(recorder, httptest.NewRequest("GET", "/api/v1/ui/settings", nil))
	if recorder.Code != 200 {
		t.Fatalf("GET %d %s", recorder.Code, recorder.Body.String())
	}
	etag := recorder.Header().Get("ETag")
	settings := session.DefaultUISettings()
	settings.HomeSections = []string{"projects", "tasks"}
	raw, _ := json.Marshal(settings)
	request := func(match, key string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("PUT", "/api/v1/ui/settings", strings.NewReader(string(raw)))
		req.Header.Set("If-Match", match)
		req.Header.Set("Idempotency-Key", key)
		rec := httptest.NewRecorder()
		s.handleUISettings(rec, req)
		return rec
	}
	if rec := request("", "first"); rec.Code != 428 {
		t.Fatalf("missing precondition %d", rec.Code)
	}
	if rec := request(etag, ""); rec.Code != 400 {
		t.Fatalf("missing key %d", rec.Code)
	}
	if rec := request(etag, "first"); rec.Code != 200 || rec.Header().Get("ETag") == etag {
		t.Fatalf("save %d %s", rec.Code, rec.Body.String())
	}
	if rec := request(etag, "second"); rec.Code != 412 {
		t.Fatalf("stale %d", rec.Code)
	}
	if rec := request(etag, "first"); rec.Code != 200 {
		t.Fatalf("replay %d", rec.Code)
	}
	req := httptest.NewRequest(http.MethodPut, "/api/v1/ui/settings", strings.NewReader(string(raw)))
	req = req.WithContext(context.WithValue(req.Context(), authCtxKey{}, authInfo{subject: "reader", scopes: scopeSet("read write")}))
	rec := httptest.NewRecorder()
	s.handleUISettings(rec, req)
	if rec.Code != 403 {
		t.Fatalf("nonadmin update %d", rec.Code)
	}
}
