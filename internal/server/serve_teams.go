package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/agentdef"
	"github.com/nemuio-o/createcode/internal/session"
)

const maxTeamMembers = 8

type teamRunRequest struct {
	CWD       string   `json:"cwd"`
	SessionID string   `json:"sessionID"`
	Prompt    string   `json:"prompt"`
	Agents    []string `json:"agents"`
}

type teamRunResult struct {
	Name      string `json:"name"`
	Model     string `json:"model,omitempty"`
	SessionID string `json:"sessionID"`
	Output    string `json:"output,omitempty"`
	Error     string `json:"error,omitempty"`
}

// handleTeamRun fans the same prompt out to independent Plan-mode sessions.
// The separate sessions keep concurrent histories isolated and make every
// specialist's response available in the normal session UI.
func (s *server) handleTeamRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	if s.ledger == nil {
		writeProblem(w, http.StatusServiceUnavailable, "team idempotency unavailable", "a durable idempotency ledger is required; no team conversation was created")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 128<<10)
	var body teamRunRequest
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "expected a JSON object within 128 KiB")
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeProblem(w, http.StatusBadRequest, "invalid body", "body must contain one JSON value")
		return
	}
	body.Prompt = strings.TrimSpace(body.Prompt)
	body.SessionID = strings.TrimSpace(body.SessionID)
	body.CWD = strings.TrimSpace(body.CWD)
	if body.Prompt == "" || len(body.Prompt) > 40_000 {
		writeProblem(w, http.StatusBadRequest, "invalid prompt", "prompt must contain between 1 and 40000 bytes")
		return
	}
	if body.SessionID == "" || len(body.Agents) < 2 || len(body.Agents) > maxTeamMembers {
		writeProblem(w, http.StatusBadRequest, "invalid team", "sessionID and between 2 and 8 agent profiles are required")
		return
	}
	source, err := s.st.GetSession(r.Context(), body.SessionID)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "session not found", "the selected conversation is unavailable")
		return
	}
	if body.CWD == "" {
		body.CWD = source.CWD
	}
	if !sameWorkspacePath(body.CWD, source.CWD) {
		writeProblem(w, http.StatusConflict, "workspace session mismatch", "team runs must use the selected conversation's workspace")
		return
	}
	if !s.requireWorkspaceSession(w, r, source.CWD, source.ID) {
		return
	}
	temporary, err := s.st.IsTemporarySession(r.Context(), source.ID)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "workspace unavailable", "temporary workspace ownership could not be checked")
		return
	}
	_, ownedTemporaryRoot, err := s.st.TemporaryWorkspaceOwner(r.Context(), source.CWD)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "workspace unavailable", "temporary workspace ownership could not be checked")
		return
	}
	if temporary || ownedTemporaryRoot {
		writeProblem(w, http.StatusConflict, "team run unavailable", "agent teams currently require a persistent project workspace")
		return
	}

	team := agent.Team{Name: "Plan review"}
	profiles := make([]*session.AgentDef, 0, len(body.Agents))
	for _, rawName := range body.Agents {
		name := strings.TrimSpace(rawName)
		if name == "" || len(name) > 128 {
			writeProblem(w, http.StatusBadRequest, "invalid team", "agent profile names must contain between 1 and 128 characters")
			return
		}
		profile, loadErr := s.st.GetAgent(r.Context(), name)
		if loadErr != nil {
			if !errors.Is(loadErr, session.ErrAgentNotFound) {
				writeProblem(w, http.StatusInternalServerError, "agent unavailable", "a selected agent profile could not be loaded")
				return
			}
			definition, fileErr := agentdef.LoadAgent(source.CWD, name)
			if fileErr != nil {
				writeProblem(w, http.StatusBadRequest, "agent unavailable", "a selected agent profile no longer exists in this workspace")
				return
			}
			profile = &session.AgentDef{Name: definition.Name, Model: definition.Model, Mode: definition.Mode, System: definition.System}
		}
		profiles = append(profiles, profile)
		team.Members = append(team.Members, agent.TeamMember{Name: name, System: profile.System, Model: profile.Model})
	}
	if err := team.Validate(); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid team", "agent profile names must be unique")
		return
	}

	childSessions := make([]string, len(profiles))
	effectiveModels := make([]string, len(profiles))
	for i, profile := range profiles {
		model := strings.TrimSpace(profile.Model)
		if model == "" {
			model = source.Model
		}
		effectiveModels[i] = model
		childID, createErr := s.st.CreateProjectSession(r.Context(), "Team: "+profile.Name, source.CWD, model)
		if createErr != nil {
			writeProblem(w, http.StatusInternalServerError, "team unavailable", "agent conversations could not be created")
			return
		}
		if modeErr := s.st.SetSessionMode(r.Context(), childID, agent.ModePlan); modeErr != nil {
			writeProblem(w, http.StatusInternalServerError, "team unavailable", "agent conversation mode could not be saved")
			return
		}
		childSessions[i] = childID
	}

	max := s.maxConcurrency()
	if max < 1 {
		max = 1
	}
	if max > len(profiles) {
		max = len(profiles)
	}
	results, err := agent.RunTeam(r.Context(), team, body.Prompt, func(ctx context.Context, member agent.TeamMember, prompt string) (string, error) {
		index := 0
		for i := range profiles {
			if profiles[i].Name == member.Name {
				index = i
				break
			}
		}
		releaseSlot, slotErr := acquireExecutionSlot(ctx, s.sem, s.wait)
		if slotErr != nil {
			return "", slotErr
		}
		defer releaseSlot()
		releaseRun, ok := s.lockSessionRun(childSessions[index])
		if !ok {
			return "", errors.New("agent conversation already has a run")
		}
		defer releaseRun()
		_, output, runErr := s.execute(withSelectedAgent(ctx, profiles[index]), childSessions[index], source.CWD, prompt, agent.ModePlan)
		status := "done"
		if runErr != nil {
			status = "error"
		}
		s.emitSession(childSessions[index], "prompt", map[string]string{"sessionID": childSessions[index], "status": status})
		return output, runErr
	}, max)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "team run failed", "the team run could not be started")
		return
	}
	response := make([]teamRunResult, 0, len(results))
	for i, result := range results {
		item := teamRunResult{Name: result.Member.Name, Model: effectiveModels[i], SessionID: childSessions[i], Output: result.Output}
		if result.Err != nil {
			item.Error = untrustedDetail(w, result.Err)
		}
		response = append(response, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": response, "mode": agent.ModePlan})
}
