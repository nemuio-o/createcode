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

func planServerSession(t *testing.T, s *server) string {
	t.Helper()
	id, err := s.st.CreateProjectSession(context.Background(), "plan", t.TempDir(), "m")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func planRequest(t *testing.T, s *server, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	s.handler().ServeHTTP(rec, req)
	return rec
}

func TestServePlanDecisionCodes(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	id := planServerSession(t, s)

	rec := planRequest(t, s, http.MethodPost, "/api/v1/sessions/"+id+"/plan/decision", `{"decision":"approve"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("decision without plan = %d, want 422: %s", rec.Code, rec.Body.String())
	}
	rec = planRequest(t, s, http.MethodGet, "/api/v1/sessions/"+id+"/plan", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET without plan = %d, want 404", rec.Code)
	}
	if _, err := s.st.SubmitPlan(context.Background(), id, session.PlanInput{
		Summary: "gate", Steps: []string{"a"}, Files: []string{"a.go"}, Verification: []string{"test"},
	}, "agent"); err != nil {
		t.Fatal(err)
	}
	rec = planRequest(t, s, http.MethodPost, "/api/v1/sessions/"+id+"/plan/decision", `{"decision":"bogus"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown decision = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	rec = planRequest(t, s, http.MethodPost, "/api/v1/sessions/"+id+"/plan/decision", `{"decision":"approve","comment":"ok"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("approve = %d: %s", rec.Code, rec.Body.String())
	}
	var plan session.Plan
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	if plan.Status != session.PlanStatusApproved || plan.Comment != "ok" {
		t.Fatalf("approved plan = %+v", plan)
	}
	rec = planRequest(t, s, http.MethodPost, "/api/v1/sessions/"+id+"/plan/decision", `{"decision":"approve"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("double approve = %d, want 409: %s", rec.Code, rec.Body.String())
	}
	rec = planRequest(t, s, http.MethodGet, "/api/v1/sessions/"+id+"/plan", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET plan = %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	if plan.Version != 1 || len(plan.History) != 2 {
		t.Fatalf("GET plan = %+v", plan)
	}
}

func TestServePlanReviseIncrementsVersion(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	id := planServerSession(t, s)
	if _, err := s.st.SubmitPlan(context.Background(), id, session.PlanInput{
		Summary: "gate", Steps: []string{"a"}, Files: []string{"a.go"}, Verification: []string{"test"},
	}, "agent"); err != nil {
		t.Fatal(err)
	}
	rec := planRequest(t, s, http.MethodPost, "/api/v1/sessions/"+id+"/plan/decision", `{"decision":"revise","comment":"again"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("revise = %d: %s", rec.Code, rec.Body.String())
	}
	var plan session.Plan
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	if plan.Version != 2 || plan.Status != session.PlanStatusDraft {
		t.Fatalf("revised plan = %+v", plan)
	}
	rec = planRequest(t, s, http.MethodPost, "/api/v1/sessions/"+id+"/plan/decision", `{"decision":"reject"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("reject draft = %d, want 409", rec.Code)
	}
}
