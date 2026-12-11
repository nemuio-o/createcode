package server

import (
	"encoding/json"
	"net/http"
	"strings"
)

func (s *server) handleSessionWorkspaceAssociation(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.st.GetSession(r.Context(), id); err != nil {
		writeProblem(w, http.StatusNotFound, "not found", "no session "+id)
		return
	}
	switch r.Method {
	case http.MethodGet:
		path, set, err := s.st.GetProjectAssociation(r.Context(), id)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "association unavailable", "project association could not be read")
			return
		}
		if !set {
			path = ""
		}
		writeJSON(w, http.StatusOK, map[string]string{"projectPath": path})
	case http.MethodPut, http.MethodDelete:
		for _, sessionID := range s.live.Active() {
			if sessionID == id {
				writeProblem(w, http.StatusConflict, "run active", "the project association cannot change while a run is active")
				return
			}
		}
		if r.Method == http.MethodDelete {
			if err := s.st.DeleteProjectAssociation(r.Context(), id); err != nil {
				writeProblem(w, http.StatusInternalServerError, "association unavailable", "project association could not be removed")
				return
			}
			writeJSON(w, http.StatusOK, map[string]string{"projectPath": ""})
			return
		}
		var body struct {
			ProjectPath string `json:"projectPath"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.ProjectPath) == "" {
			writeProblem(w, http.StatusBadRequest, "invalid association", "projectPath is required")
			return
		}
		if _, err := s.st.GetProject(r.Context(), body.ProjectPath); err != nil {
			writeProblem(w, http.StatusNotFound, "project unavailable", "the selected project is not registered")
			return
		}
		if err := s.st.SetProjectAssociation(r.Context(), id, body.ProjectPath); err != nil {
			writeProblem(w, http.StatusInternalServerError, "association unavailable", "project association could not be saved")
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"projectPath": body.ProjectPath})
	default:
		w.Header().Set("Allow", "GET, PUT, DELETE")
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET, PUT or DELETE")
	}
}
