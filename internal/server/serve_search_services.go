package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/search"
)

const searchProviderSetting = "search.provider"

// handleSearchService selects a web search service and stores its key.
func (s *server) handleSearchService(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut && r.Method != http.MethodDelete {
		w.Header().Set("Allow", "PUT, DELETE")
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use PUT or DELETE")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	id := strings.TrimSpace(r.PathValue("service"))
	if r.Method == http.MethodDelete {
		s.deleteSearchService(w, r, id)
		return
	}
	s.putSearchService(w, r, id)
}

func (s *server) putSearchService(w http.ResponseWriter, r *http.Request, id string) {
	isSearxng := strings.EqualFold(id, "searxng")
	svc, ok := search.FindService(id)
	if !isSearxng && !ok {
		writeProblem(w, http.StatusNotFound, "unknown search service", "choose searxng, brave, tavily, exa, or serper")
		return
	}
	key := ""
	if r.ContentLength != 0 {
		var input struct {
			APIKey string `json:"apiKey"`
		}
		if !decodeSingleJSONObject(w, r, 12<<10, "invalid search service", "provide an API key", &input) {
			return
		}
		var err error
		if key, err = readSingleLineAPIKey(input.APIKey, false); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid API key", err.Error())
			return
		}
	}
	if isSearxng {
		if key != "" {
			writeProblem(w, http.StatusBadRequest, "invalid search service", "SearXNG does not use an API key")
			return
		}
		if strings.TrimSpace(search.SearxngBaseURL(workspaceRoot(r))) == "" {
			writeProblem(w, http.StatusConflict, "SearXNG not set up", "set up SearXNG first")
			return
		}
		if err := saveSearchChoice("searxng"); err != nil {
			writeProblem(w, http.StatusInternalServerError, "settings unavailable", "the search choice could not be saved")
			return
		}
		s.writeSearchSetup(w, r, http.StatusOK)
		return
	}
	if key != "" && !secureCredentialTransport(s, r) {
		writeProblem(w, http.StatusBadRequest, "secure connection required", "search keys may be submitted only over local IPC, loopback HTTP, or HTTPS")
		return
	}
	if key != "" && svc.Custom != nil && !config.PlainHTTPAllowed(svc.Custom.URL) {
		writeProblem(w, http.StatusBadRequest, "https required", "use an https search URL for non-local hosts when saving a key")
		return
	}
	if key != "" {
		if _, err := config.ReplaceSecretKey(svc.KeyName(), key); err != nil {
			writeProblem(w, http.StatusInternalServerError, "key not saved", "the API key could not be saved")
			return
		}
	}
	if svc.Custom == nil && search.ServiceKeySource(svc.ID) == "" {
		writeProblem(w, http.StatusConflict, "no API key", "save an API key for this service first")
		return
	}
	if err := saveSearchChoice(svc.ID); err != nil {
		writeProblem(w, http.StatusInternalServerError, "settings unavailable", "the search choice could not be saved")
		return
	}
	s.writeSearchSetup(w, r, http.StatusOK)
}

func (s *server) deleteSearchService(w http.ResponseWriter, r *http.Request, id string) {
	svc, ok := search.FindService(id)
	if !ok {
		writeProblem(w, http.StatusNotFound, "unknown search service", "choose brave, tavily, exa, or serper")
		return
	}
	if _, err := config.RemoveSecretKeys(svc.KeyName(), 0); err != nil {
		writeProblem(w, http.StatusInternalServerError, "key not removed", "the API key could not be removed")
		return
	}
	// A custom service keeps its saved choice while its key is gone.
	if svc.Custom != nil {
		s.writeSearchSetup(w, r, http.StatusOK)
		return
	}
	if search.ServiceKeySource(svc.ID) != "environment" {
		err := updateUserSettingsRetry(func(current map[string]string) (map[string]*string, bool) {
			if !strings.EqualFold(strings.TrimSpace(current[searchProviderSetting]), svc.ID) {
				return nil, false
			}
			return map[string]*string{searchProviderSetting: nil}, true
		})
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "settings unavailable", "the search choice could not be cleared")
			return
		}
	}
	s.writeSearchSetup(w, r, http.StatusOK)
}

func saveSearchChoice(id string) error {
	return updateUserSettingsRetry(func(map[string]string) (map[string]*string, bool) {
		value := id
		return map[string]*string{searchProviderSetting: &value}, true
	})
}

// handleSearchServiceCheck runs one small query against a selected service.
func (s *server) handleSearchServiceCheck(w http.ResponseWriter, r *http.Request, id string) {
	svc, ok := search.FindService(id)
	if !ok {
		writeProblem(w, http.StatusBadRequest, "unknown search service", "choose brave, tavily, exa, serper, or a custom service")
		return
	}
	key := search.ServiceKey(svc.ID)
	if key == "" && svc.Custom == nil {
		writeJSON(w, http.StatusOK, searchCheckResult{Message: "Save an API key for this service first."})
		return
	}
	provider, err := search.NewService(svc.ID, key)
	if err != nil {
		if svc.Custom == nil {
			writeJSON(w, http.StatusOK, searchCheckResult{Message: "Save an API key for this service first."})
			return
		}
		writeJSON(w, http.StatusOK, searchCheckResult{Message: "Could not use this search service."})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), searchCheckTimeout)
	defer cancel()
	results, err := provider.Search(ctx, "createcode", 3)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			writeJSON(w, http.StatusOK, searchCheckResult{Message: "The search service did not answer within 8 seconds."})
			return
		}
		var statusErr *search.HTTPError
		if errors.As(err, &statusErr) {
			// Brave answers 422 to a key it does not know; the query is fixed and valid.
			brave := svc.ID == "brave" || (svc.Custom != nil && svc.Custom.Format == "brave")
			if brave && statusErr.Status == http.StatusUnprocessableEntity {
				statusErr.Status = http.StatusUnauthorized
			}
			switch statusErr.Status {
			case http.StatusUnauthorized, http.StatusForbidden:
				writeJSON(w, http.StatusOK, searchCheckResult{Status: statusErr.Status, Message: "The service rejected the API key."})
			case http.StatusTooManyRequests:
				writeJSON(w, http.StatusOK, searchCheckResult{Status: statusErr.Status, Message: "The service says its limit is reached. Try again later or check your plan."})
			default:
				writeJSON(w, http.StatusOK, searchCheckResult{Status: statusErr.Status, Message: fmt.Sprintf("The service returned HTTP %d.", statusErr.Status)})
			}
			return
		}
		var formatErr *search.FormatError
		if errors.As(err, &formatErr) {
			writeJSON(w, http.StatusOK, searchCheckResult{Status: http.StatusOK, Message: "The answer does not have the expected format."})
			return
		}
		writeJSON(w, http.StatusOK, searchCheckResult{Message: "Could not reach the search service."})
		return
	}
	result := searchCheckResult{OK: true, Status: http.StatusOK, Results: len(results)}
	if len(results) == 0 {
		result.Message = "Connected, but the test query returned no results."
	}
	writeJSON(w, http.StatusOK, result)
}
