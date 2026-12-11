package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/nemuio-o/createcode/internal/share"
)

// publicSharePath reports whether path is a single-segment share link. Share
// links are public read capabilities; other paths keep their normal auth.
func publicSharePath(path string) bool {
	const prefix = "/share/"
	if !strings.HasPrefix(path, prefix) {
		return false
	}
	rest := strings.TrimPrefix(path, prefix)
	return rest != "" && !strings.ContainsAny(rest, `/\`)
}

// handlePublicShare serves a share link without API authentication. The token
// itself is the capability; the content is already masked.
func (s *server) handlePublicShare(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	if s.shares == nil {
		writeProblem(w, http.StatusServiceUnavailable, "shares unavailable", "the share store is not configured")
		return
	}
	snap, err := s.shares.Get(r.Context(), r.PathValue("token"))
	if err != nil {
		writeShareError(w, err)
		return
	}
	if strings.EqualFold(r.URL.Query().Get("format"), "json") {
		writeJSON(w, http.StatusOK, snap)
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, snap.Markdown())
}

// handleShares lists shares (GET) and creates a snapshot (POST).
func (s *server) handleShares(w http.ResponseWriter, r *http.Request) {
	if s.shares == nil {
		writeProblem(w, http.StatusServiceUnavailable, "shares unavailable", "the share store is not configured")
		return
	}
	switch r.Method {
	case http.MethodGet:
		items, err := s.shares.List(r.Context())
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "list failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, share.ListResponse{Items: items})
	case http.MethodPost:
		var body share.CreateRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
			return
		}
		sessionID := strings.TrimSpace(body.SessionID)
		if sessionID == "" {
			sessionID = strings.TrimSpace(body.Session)
		}
		if sessionID == "" {
			writeProblem(w, http.StatusBadRequest, "session required", "session_id is required")
			return
		}
		allowed, err := s.apiSubjectOwnsTemporarySession(r, sessionID)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "session unavailable", "temporary session ownership could not be checked")
			return
		}
		if !allowed {
			writeProblem(w, http.StatusNotFound, "not found", "no session "+sessionID)
			return
		}
		ttl, err := share.ParseTTL(body.TTL)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid ttl", "ttl must be a duration such as 7d or 168h")
			return
		}
		snap, err := s.shares.Create(r.Context(), s.st, sessionID, ttl)
		if err != nil {
			switch {
			case errors.Is(err, share.ErrInvalidTTL), errors.Is(err, share.ErrTTLTooLong):
				writeProblem(w, http.StatusBadRequest, "invalid ttl", err.Error())
			case errors.Is(err, sql.ErrNoRows):
				writeProblem(w, http.StatusNotFound, "not found", "no session "+sessionID)
			default:
				writeProblem(w, http.StatusInternalServerError, "share failed", err.Error())
			}
			return
		}
		writeJSON(w, http.StatusCreated, share.CreateResponse{
			Token:     snap.Token,
			SessionID: snap.SessionID,
			ExpiresAt: snap.ExpiresAt,
			URL:       "/share/" + snap.Token,
		})
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or POST")
	}
}

// handleShareItem revokes a share immediately.
func (s *server) handleShareItem(w http.ResponseWriter, r *http.Request) {
	if s.shares == nil {
		writeProblem(w, http.StatusServiceUnavailable, "shares unavailable", "the share store is not configured")
		return
	}
	if r.Method != http.MethodDelete {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use DELETE")
		return
	}
	token := r.PathValue("token")
	if err := s.shares.Revoke(token); err != nil {
		writeShareError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, share.RevokeResponse{Token: token, Revoked: true})
}

func writeShareError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, share.ErrExpired):
		writeProblem(w, http.StatusGone, "share expired", "this share link has expired")
	case errors.Is(err, share.ErrNotFound), errors.Is(err, share.ErrInvalidToken):
		writeProblem(w, http.StatusNotFound, "not found", "no share for this token")
	default:
		writeProblem(w, http.StatusInternalServerError, "share unavailable", "the share could not be read")
	}
}
