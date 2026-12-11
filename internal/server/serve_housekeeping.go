package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/nemuio-o/createcode/internal/retention"
)

func (s *server) handleHousekeeping(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	dryRun := false
	if value := r.URL.Query().Get("dryRun"); value != "" {
		dryRun = truthyQuery(value)
	}
	if value := r.URL.Query().Get("dry_run"); value != "" {
		dryRun = truthyQuery(value)
	}
	if r.Body != nil {
		var body struct {
			DryRun      bool `json:"dryRun"`
			DryRunSnake bool `json:"dry_run"`
		}
		err := json.NewDecoder(r.Body).Decode(&body)
		if err != nil && !errors.Is(err, io.EOF) {
			writeProblem(w, http.StatusBadRequest, "invalid body", "expected JSON {\"dryRun\":true}")
			return
		}
		if body.DryRun || body.DryRunSnake {
			dryRun = true
		}
	}

	var sweeper *retention.Sweeper
	if strings.TrimSpace(s.retentionBase) != "" {
		sweeper = retention.NewAt(s.retentionBase)
	} else {
		var err error
		sweeper, err = retention.Default()
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "housekeeping unavailable", err.Error())
			return
		}
	}
	reports, err := sweeper.SweepAll(r.Context(), retention.DefaultPolicies(), dryRun)
	totalBytes := int64(0)
	deleted, rotated, failed := 0, 0, 0
	for _, report := range reports {
		totalBytes += report.Bytes
		deleted += report.Deleted
		rotated += report.Rotated
		failed += report.Failed
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "housekeeping failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"dryRun":  dryRun,
		"reports": reports,
		"bytes":   totalBytes,
		"deleted": deleted,
		"rotated": rotated,
		"failed":  failed,
	})
}

func truthyQuery(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
