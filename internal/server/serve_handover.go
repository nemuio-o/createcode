package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/checkpoint"
	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/session"
	"github.com/nemuio-o/createcode/internal/tool"
)

// handoverEntry is one handover file and its current contents.
type handoverEntry struct {
	Path    string `json:"path"`
	Exists  bool   `json:"exists"`
	Text    string `json:"text"`
	Bytes   int    `json:"bytes"`
	Limited bool   `json:"limited,omitempty"`
}

// handoverReadLimit caps how much of one file is returned to the client.
const handoverReadLimit = 256 << 10

// handleHandover reads (GET) or writes (PUT) the handover files configured for
// a workspace. PUT writes one file named in the body.
func (s *server) handleHandover(w http.ResponseWriter, r *http.Request) {
	root := workspaceRoot(r)
	switch r.Method {
	case http.MethodGet:
		files := config.HandoverFiles(root)
		items := make([]handoverEntry, 0, len(files))
		for _, rel := range files {
			items = append(items, readHandoverFile(root, rel))
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	case http.MethodPut:
		if !s.requireAdmin(w, r) {
			return
		}
		var body struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
			return
		}
		rel := strings.TrimSpace(strings.ReplaceAll(body.Path, "\\", "/"))
		if !handoverFileAllowed(config.HandoverFiles(root), rel) {
			writeProblem(w, http.StatusBadRequest, "invalid path", "choose one of the handover files set in settings")
			return
		}
		full, ok := safeWorkspacePath(root, rel, false)
		if !ok {
			writeProblem(w, http.StatusBadRequest, "invalid path", "the path is outside the workspace")
			return
		}
		old, _ := os.ReadFile(full)
		if err := tool.CheckNoNewSecret(rel, old, []byte(body.Content)); err != nil {
			writeProblem(w, http.StatusBadRequest, "secret in handover", err.Error())
			return
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			writeProblem(w, http.StatusInternalServerError, "write failed", "the folder could not be created")
			return
		}
		if err := writeFileAtomic(full, []byte(body.Content)); err != nil {
			writeProblem(w, http.StatusInternalServerError, "write failed", "the handover file could not be saved")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"path": rel, "bytes": len(body.Content)})
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or PUT")
	}
}

func readHandoverFile(root, rel string) handoverEntry {
	entry := handoverEntry{Path: rel}
	full, ok := safeWorkspacePath(root, rel, false)
	if !ok {
		return entry
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return entry
	}
	entry.Exists = true
	entry.Bytes = len(data)
	text := string(data)
	if len(text) > handoverReadLimit {
		text = strings.ToValidUTF8(text[:handoverReadLimit], "") + "\n…(truncated)"
		entry.Limited = true
	}
	entry.Text = text
	return entry
}

func handoverFileAllowed(files []string, rel string) bool {
	for _, candidate := range files {
		if strings.EqualFold(strings.ReplaceAll(candidate, "\\", "/"), rel) {
			return true
		}
	}
	return false
}

// handleSessionHandover generates a handover draft for a session without
// writing anything.
func (s *server) handleSessionHandover(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	id := r.PathValue("id")
	sess, err := s.st.GetSession(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "not found", "no session "+id)
		return
	}
	messages, err := s.st.Messages(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "read failed", "the session messages could not be read")
		return
	}
	draft := buildHandoverDraft(r, s, sess, messages)
	writeJSON(w, http.StatusOK, map[string]any{"markdown": draft, "title": sess.Title})
}

// buildHandoverDraft assembles the Markdown handover draft.
func buildHandoverDraft(r *http.Request, s *server, sess *session.Session, messages []session.StoredMessage) string {
	title := strings.TrimSpace(sess.Title)
	if title == "" {
		title = "Untitled session"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Handover: %s\n\n", title)
	fmt.Fprintf(&b, "Generated %s from session %s.\n", time.Now().Format("2006-01-02 15:04"), sess.ID)

	goal := ""
	if s.ledger != nil && sess.ID != "" {
		if runs, err := s.ledger.ListRunsBySession(r.Context(), sess.ID, 20); err == nil {
			for _, runRecord := range runs {
				if strings.TrimSpace(runRecord.Goal) != "" {
					goal = runRecord.Goal
					break
				}
			}
		}
	}
	if goal == "" {
		for _, message := range messages {
			if message.Message.Role == provider.RoleUser && strings.TrimSpace(message.Message.Content) != "" {
				goal = firstLine(message.Message.Content, 200)
				break
			}
		}
	}
	if goal != "" {
		fmt.Fprintf(&b, "\n## Goal\n\n%s\n", goal)
	}

	var requests []string
	for i := len(messages) - 1; i >= 0 && len(requests) < 5; i-- {
		message := messages[i]
		if message.Message.Role != provider.RoleUser {
			continue
		}
		line := firstLine(message.Message.Content, 160)
		if line == "" {
			continue
		}
		requests = append(requests, "- "+line)
	}
	if len(requests) > 0 {
		b.WriteString("\n## Recent requests\n\n")
		b.WriteString(strings.Join(requests, "\n"))
		b.WriteString("\n")
	}

	if changed := sessionChangedFiles(r, s, sess.ID); len(changed) > 0 {
		b.WriteString("\n## Changed files\n\n")
		for _, path := range changed {
			b.WriteString("- " + path + "\n")
		}
	}

	if approvals, err := s.st.ListApprovals(r.Context(), session.ApprovalPending, 500); err == nil {
		var open []string
		for _, approval := range approvals {
			if approval.Session == sess.ID {
				open = append(open, "- "+approval.Tool)
			}
		}
		if len(open) > 0 {
			b.WriteString("\n## Open approvals\n\n")
			b.WriteString(strings.Join(open, "\n"))
			b.WriteString("\n")
		}
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

func sessionChangedFiles(r *http.Request, s *server, sessionID string) []string {
	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		return nil
	}
	entries, err := cp.Original(r.Context(), sessionID)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry.Path)
	}
	return out
}

func firstLine(text string, limit int) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if runes := []rune(line); len(runes) > limit {
			return string(runes[:limit]) + "…"
		}
		return line
	}
	return ""
}
