package server

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/nemuio-o/createcode/internal/notify"
)

type notifyWebhookSettings struct {
	Configured bool   `json:"configured"`
	Source     string `json:"source"`
}

// handleNotifyWebhookSettings manages a Slack-compatible webhook without ever
// returning its URL. PUT stores it in the current user's protected secret store.
func (s *server) handleNotifyWebhookSettings(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		configured, source, err := notify.WebhookStatus()
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "webhook settings unavailable", "the protected secret store could not be read")
			return
		}
		writeJSON(w, http.StatusOK, notifyWebhookSettings{Configured: configured, Source: source})
	case http.MethodPut:
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		var input struct {
			WebhookSecret string `json:"webhookSecret"`
		}
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&input); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid body", "expected a webhookSecret string")
			return
		}
		if err := dec.Decode(new(any)); err != io.EOF {
			writeProblem(w, http.StatusBadRequest, "invalid body", "provide one JSON object")
			return
		}
		if err := notify.SetWebhook(input.WebhookSecret); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid webhook URL", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, notifyWebhookSettings{Configured: true, Source: "secret-store"})
	case http.MethodDelete:
		if err := notify.ClearWebhook(); err != nil {
			writeProblem(w, http.StatusInternalServerError, "webhook settings unavailable", "the protected secret store could not be updated")
			return
		}
		configured, source, err := notify.WebhookStatus()
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "webhook settings unavailable", "the protected secret store could not be read")
			return
		}
		writeJSON(w, http.StatusOK, notifyWebhookSettings{Configured: configured, Source: source})
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET, PUT, or DELETE")
	}
}
