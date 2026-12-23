package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/nemuio-o/createcode/internal/session"
)

type planDecisionRequest struct {
	Decision string `json:"decision"`
	// Version is the plan version the caller read. Without it the newest version is decided.
	Version int    `json:"version,omitempty"`
	Comment string `json:"comment,omitempty"`
}

type waitingPlansResponse struct {
	Items []session.WaitingPlan `json:"items"`
}

// handleWaitingPlans lists the plans that wait for a decision in every thread the caller may see.
func (s *server) handleWaitingPlans(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	resp := waitingPlansResponse{Items: []session.WaitingPlan{}}
	if s.st == nil {
		writeJSON(w, http.StatusOK, resp)
		return
	}
	plans, err := s.st.ListWaitingPlans(r.Context(), 200)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "list failed", "plans could not be read")
		return
	}
	for _, plan := range plans {
		allowed, err := s.apiSubjectOwnsTemporarySession(r, plan.Session)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "list failed", "temporary session ownership could not be checked")
			return
		}
		if allowed {
			resp.Items = append(resp.Items, plan)
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *server) handleSessionPlan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	id := r.PathValue("id")
	if _, err := s.st.GetSession(r.Context(), id); err != nil {
		writeProblem(w, http.StatusNotFound, "session not found", "select an existing session")
		return
	}
	plan, err := s.st.GetPlan(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "plan unavailable", err.Error())
		return
	}
	if plan == nil {
		writeProblem(w, http.StatusNotFound, "plan not found", "this session has not submitted a plan")
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *server) handleSessionPlanDecision(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	id := r.PathValue("id")
	if _, err := s.st.GetSession(r.Context(), id); err != nil {
		writeProblem(w, http.StatusNotFound, "session not found", "select an existing session")
		return
	}
	var body planDecisionRequest
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid decision", "invalid JSON body")
		return
	}
	decision := strings.ToLower(strings.TrimSpace(body.Decision))
	switch decision {
	case session.PlanDecisionApprove, session.PlanDecisionRevise, session.PlanDecisionReject:
	default:
		writeProblem(w, http.StatusBadRequest, "invalid decision", "decision must be approve, revise, or reject")
		return
	}
	plan, err := s.st.DecidePlanVersion(r.Context(), id, body.Version, decision, body.Comment, s.actorOf(r))
	switch {
	case err == nil:
	case errors.Is(err, session.ErrPlanNotFound):
		writeProblem(w, http.StatusUnprocessableEntity, "plan not submitted", "submit a plan before deciding it")
		return
	case errors.Is(err, session.ErrPlanChanged):
		writeProblemCode(w, http.StatusConflict, "plan_changed", "a newer version of this plan was submitted; read it before deciding")
		return
	case errors.Is(err, session.ErrPlanAlreadyApproved):
		writeProblem(w, http.StatusConflict, "plan already approved", "this plan has already been approved")
		return
	case errors.Is(err, session.ErrPlanNotAwaitingApproval):
		writeProblem(w, http.StatusConflict, "plan not awaiting approval", "the current plan cannot receive this decision")
		return
	default:
		writeProblem(w, http.StatusInternalServerError, "decision failed", err.Error())
		return
	}
	s.emitSession(id, "plan", map[string]any{"version": plan.Version, "status": plan.Status, "decision": plan.Decision})
	writeJSON(w, http.StatusOK, plan)
}

func (s *server) checkBuildPlanGate(r *http.Request, sessionID, mode string) (*session.Plan, error) {
	if s.st == nil || sessionID == "" || mode != "build" {
		return nil, nil
	}
	return s.st.PlanGate(r.Context(), sessionID)
}
