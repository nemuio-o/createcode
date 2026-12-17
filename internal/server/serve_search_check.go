package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/netguard"
	"github.com/nemuio-o/createcode/internal/search"
)

const (
	searchCheckTimeout  = 8 * time.Second
	searchCheckMaxBytes = 2 << 20

	notSearxngJSONMessage = "The server answered, but it does not look like SearXNG JSON output."
)

func (s *server) handleSearchCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}

	if !s.requireAdmin(w, r) {
		return
	}
	var body struct {
		URL     string `json:"url"`
		Service string `json:"service"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
		return
	}
	raw := strings.TrimSpace(body.URL)
	if service := strings.TrimSpace(body.Service); service != "" {
		if raw != "" {
			writeProblem(w, http.StatusBadRequest, "invalid body", "provide either url or service, not both")
			return
		}
		s.handleSearchServiceCheck(w, r, service)
		return
	}
	if raw == "" {
		raw = search.SearxngBaseURL(workspaceRoot(r))
		if raw == "" {
			writeJSON(w, http.StatusOK, searchCheckResult{
				Message: "Set a SearXNG URL in settings or SEARXNG_URL, then check again.",
			})
			return
		}
	}
	base, target, err := searxngCheckTarget(raw)
	if err != nil {
		writeJSON(w, http.StatusOK, searchCheckResult{
			Message: "Enter an http:// or https:// URL for the SearXNG instance.",
			URL:     raw,
		})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), searchCheckTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		writeJSON(w, http.StatusOK, searchCheckResult{
			Message: "The SearXNG URL could not be used.",
			URL:     base,
		})
		return
	}
	req.Header.Set("Accept", "application/json")

	resp, err := netguard.SafeHTTPClient(true).Do(req)
	if err != nil {

		message := "Could not reach SearXNG. Check the URL and that the instance is running."
		if errors.Is(err, context.DeadlineExceeded) {
			message = "Could not reach SearXNG within 8 seconds. Check the URL and that the instance is running."
		}
		writeJSON(w, http.StatusOK, searchCheckResult{Message: message, URL: base})
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusForbidden {
		writeJSON(w, http.StatusOK, searchCheckResult{
			Status:  resp.StatusCode,
			Message: `SearXNG refused JSON (403). Add "json" to search.formats in its settings.yml and restart it.`,
			URL:     base,
		})
		return
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		writeJSON(w, http.StatusOK, searchCheckResult{
			Status:  resp.StatusCode,
			Message: "SearXNG returned HTTP " + resp.Status + ".",
			URL:     base,
		})
		return
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, searchCheckMaxBytes+1))
	if err != nil {
		writeJSON(w, http.StatusOK, searchCheckResult{
			Status:  resp.StatusCode,
			Message: "The SearXNG response could not be read.",
			URL:     base,
		})
		return
	}
	if len(data) > searchCheckMaxBytes {
		writeJSON(w, http.StatusOK, searchCheckResult{
			Status:  resp.StatusCode,
			Message: "The SearXNG response was too large to inspect.",
			URL:     base,
		})
		return
	}
	if !json.Valid(data) {
		writeJSON(w, http.StatusOK, searchCheckResult{
			Status:  resp.StatusCode,
			Message: `SearXNG returned a non-JSON response. Add "json" to search.formats in its settings.yml and restart it.`,
			URL:     base,
		})
		return
	}

	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(data, &envelope); err != nil {
		writeJSON(w, http.StatusOK, searchCheckResult{
			Status:  resp.StatusCode,
			Message: notSearxngJSONMessage,
			URL:     base,
		})
		return
	}
	rawResults, present := envelope["results"]
	var parsedResults any
	if !present || json.Unmarshal(rawResults, &parsedResults) != nil {
		writeJSON(w, http.StatusOK, searchCheckResult{
			Status:  resp.StatusCode,
			Message: notSearxngJSONMessage,
			URL:     base,
		})
		return
	}
	items, isArray := parsedResults.([]any)
	if !isArray {
		writeJSON(w, http.StatusOK, searchCheckResult{
			Status:  resp.StatusCode,
			Message: notSearxngJSONMessage,
			URL:     base,
		})
		return
	}
	result := searchCheckResult{OK: true, Status: resp.StatusCode, Results: len(items), URL: base}
	if len(items) == 0 {
		result.Message = "Connected, but the test query returned no results."
	}
	writeJSON(w, http.StatusOK, result)
}

type searchCheckResult struct {
	OK      bool   `json:"ok"`
	Status  int    `json:"status"`
	Results int    `json:"results"`
	Message string `json:"message"`
	URL     string `json:"url"`
}

func searxngCheckTarget(raw string) (base, target string, err error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || hasControlCharacters(raw) {
		return "", "", errInvalidSearchURL
	}
	u, parseErr := url.Parse(raw)
	if parseErr != nil {
		return "", "", errInvalidSearchURL
	}
	if scheme := strings.ToLower(u.Scheme); scheme != "http" && scheme != "https" {
		return "", "", errInvalidSearchURL
	}
	if u.Host == "" {
		return "", "", errInvalidSearchURL
	}
	baseCopy := *u
	baseCopy.RawQuery = ""
	baseCopy.ForceQuery = false
	baseCopy.Fragment = ""
	basePath := strings.TrimRight(u.Path, "/")
	path := basePath
	if !strings.HasSuffix(path, "/search") {
		path += "/search"
	}
	baseCopy.Path = basePath
	baseCopy.RawPath = ""
	u.Path = path
	u.RawPath = ""
	u.Fragment = ""
	u.RawQuery = url.Values{"q": {"createcode"}, "format": {"json"}}.Encode()
	return baseCopy.String(), u.String(), nil
}

var errInvalidSearchURL = errors.New("invalid SearXNG URL")
