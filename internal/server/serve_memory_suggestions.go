package server

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/session"
)

// preferenceSentenceRE finds user statements that sound like a lasting
// preference.
var preferenceSentenceRE = regexp.MustCompile(`(?i)\b(remember|always|never|from now on|from now|don't ever|do not ever|no longer)\b|(覚えて|必ず|絶対に|今後|これからは|いつも)`)

var sentenceSplitRE = regexp.MustCompile(`[.!?。！？\n]+`)

// memorySuggestion is one candidate memory line and the message it came from.
type memorySuggestion struct {
	Text string `json:"text"`
	Seq  int    `json:"seq"`
}

// handleMemorySuggestions returns up to five candidate memory lines derived
// from a session. Appending uses the existing POST /api/v1/memory.
func (s *server) handleMemorySuggestions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	id := r.PathValue("id")
	if _, err := s.st.GetSession(r.Context(), id); err != nil {
		writeProblem(w, http.StatusNotFound, "not found", "no session "+id)
		return
	}
	messages, err := s.st.Messages(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "read failed", "the session messages could not be read")
		return
	}
	items := memorySuggestionsFrom(messages)
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// memorySuggestionsFrom extracts explicit preference statements and repeated
// user lines, newest first, at most five.
func memorySuggestionsFrom(messages []session.StoredMessage) []memorySuggestion {
	out := []memorySuggestion{}
	seen := map[string]bool{}
	counts := map[string]int{}
	latestSeq := map[string]int{}

	for _, message := range messages {
		if message.Message.Role != provider.RoleUser {
			continue
		}
		content := strings.TrimSpace(message.Message.Content)
		if content == "" || strings.HasPrefix(content, "Attached file:") {
			continue
		}
		if key, ok := repeatedCandidate(content); ok {
			counts[key]++
			latestSeq[key] = message.Seq
		}
		for _, sentence := range sentenceSplitRE.Split(content, -1) {
			text := strings.TrimSpace(sentence)
			if len([]rune(text)) < 6 || len([]rune(text)) > 300 || !preferenceSentenceRE.MatchString(text) {
				continue
			}
			key := strings.ToLower(text)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, memorySuggestion{Text: text, Seq: message.Seq})
		}
	}

	// A line the user repeated is treated as a correction worth remembering.
	for key, count := range counts {
		if count < 2 || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, memorySuggestion{Text: key, Seq: latestSeq[key]})
	}

	if len(out) > 5 {
		out = out[:5]
	}
	if out == nil {
		out = []memorySuggestion{}
	}
	return out
}

// repeatedCandidate returns the normalised form of a user line that can be
// considered for a repeated-correction suggestion.
func repeatedCandidate(content string) (string, bool) {
	if len([]rune(content)) < 6 || len([]rune(content)) > 200 {
		return "", false
	}
	if strings.ContainsAny(content, "\r\n") {
		return "", false
	}
	return strings.ToLower(strings.TrimSpace(content)), true
}
