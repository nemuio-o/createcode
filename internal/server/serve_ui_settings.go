package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/session"
)

func (s *server) handleUISettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		settings, etag, err := s.st.ReadUISettings(r.Context())
		if err != nil {
			writeProblem(w, 500, "settings unavailable", err.Error())
			return
		}
		w.Header().Set("ETag", etag)
		writeJSON(w, 200, settings)
	case http.MethodPut:
		if !s.requireAdmin(w, r) || !requireIdempotencyKey(w, r) {
			return
		}
		expected := strings.TrimSpace(r.Header.Get("If-Match"))
		if len(strings.TrimSpace(r.Header.Get("Idempotency-Key"))) > 200 {
			writeProblem(w, 400, "invalid idempotency key", "Idempotency-Key must not exceed 200 characters")
			return
		}
		if expected == "" {
			writeProblem(w, 428, "precondition required", "If-Match is required for settings updates")
			return
		}
		var settings session.UISettings
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&settings); err != nil {
			writeProblem(w, 400, "invalid settings", err.Error())
			return
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			writeProblem(w, 400, "invalid settings", "expected one JSON settings object")
			return
		}
		if err := settings.Validate(); err != nil {
			writeProblem(w, 400, "invalid settings", err.Error())
			return
		}
		updated, etag, err := s.st.WriteUISettings(r.Context(), expected, settings, strings.TrimSpace(r.Header.Get("Idempotency-Key")))
		if errors.Is(err, session.ErrUISettingsConflict) {
			writeProblem(w, 412, "settings changed", "Reload settings before saving again")
			return
		}
		if errors.Is(err, session.ErrUISettingsIdempotency) {
			writeProblem(w, 422, "idempotency mismatch", err.Error())
			return
		}
		if err != nil {
			writeProblem(w, 500, "settings unavailable", err.Error())
			return
		}
		current, _, err := s.st.ReadUISettings(r.Context())
		if err != nil {
			writeProblem(w, 500, "settings unavailable", err.Error())
			return
		}
		if _, err = s.st.PruneReadNotifications(r.Context(), current.NotificationRetentionDays, time.Now()); err != nil {
			writeProblem(w, 500, "notification cleanup failed", err.Error())
			return
		}
		w.Header().Set("ETag", etag)
		writeJSON(w, 200, updated)
	default:
		w.Header().Set("Allow", "GET, PUT")
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}
