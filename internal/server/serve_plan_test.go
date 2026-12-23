package server

import (
	"context"
	"encoding/json"
	"fmt"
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

func TestServePlanDecisionRefusesAPlanThatChanged(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	id := planServerSession(t, s)
	submit := func(summary string) *session.Plan {
		t.Helper()
		plan, err := s.st.SubmitPlan(context.Background(), id, session.PlanInput{
			Summary: summary, Steps: []string{"a"}, Files: []string{"a.go"}, Verification: []string{"test"},
		}, "agent")
		if err != nil {
			t.Fatal(err)
		}
		return plan
	}
	path := "/api/v1/sessions/" + id + "/plan/decision"
	read := submit("first")
	newer := submit("second")
	if newer.Version == read.Version {
		t.Fatalf("both plans have version %d", read.Version)
	}
	for _, decision := range []string{"approve", "revise", "reject"} {
		rec := planRequest(t, s, http.MethodPost, path, fmt.Sprintf(`{"decision":%q,"version":%d}`, decision, read.Version))
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"code":"plan_changed"`) {
			t.Fatalf("%s of an old version = %d %s, want 409 plan_changed", decision, rec.Code, rec.Body.String())
		}
	}
	plan, err := s.st.GetPlan(context.Background(), id)
	if err != nil || plan.Version != newer.Version || plan.Status != session.PlanStatusAwaitingApproval {
		t.Fatalf("plan after refused decisions = %+v err=%v", plan, err)
	}
	rec := planRequest(t, s, http.MethodPost, path, fmt.Sprintf(`{"decision":"approve","version":%d}`, newer.Version))
	if rec.Code != http.StatusOK {
		t.Fatalf("approve of the newest version = %d: %s", rec.Code, rec.Body.String())
	}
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

func TestServeWaitingPlansListsUndecidedPlans(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	id := planServerSession(t, s)
	list := func() []session.WaitingPlan {
		t.Helper()
		rec := planRequest(t, s, http.MethodGet, "/api/v1/plans", "")
		var body struct {
			Items []session.WaitingPlan `json:"items"`
		}
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &body) != nil || body.Items == nil {
			t.Fatalf("GET /api/v1/plans = %d %s", rec.Code, rec.Body.String())
		}
		return body.Items
	}
	if got := list(); len(got) != 0 {
		t.Fatalf("before a plan = %+v", got)
	}
	if _, err := s.st.SubmitPlan(context.Background(), id, session.PlanInput{Summary: "add the gate", Steps: []string{"one"}, Files: []string{"a.go"}, Verification: []string{"go test"}}, "agent"); err != nil {
		t.Fatal(err)
	}
	if got := list(); len(got) != 1 || got[0].Session != id || got[0].Summary != "add the gate" || got[0].Steps != 1 {
		t.Fatalf("waiting plans = %+v", got)
	}
	if rec := planRequest(t, s, http.MethodPost, "/api/v1/sessions/"+id+"/plan/decision", `{"decision":"reject"}`); rec.Code != http.StatusOK {
		t.Fatalf("reject = %d %s", rec.Code, rec.Body.String())
	}
	if got := list(); len(got) != 0 {
		t.Fatalf("after the decision = %+v", got)
	}
	if rec := planRequest(t, s, http.MethodPost, "/api/v1/plans", "{}"); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/v1/plans = %d", rec.Code)
	}
}
