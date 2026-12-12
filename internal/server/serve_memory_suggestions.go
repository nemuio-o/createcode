package server

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/session"
)

var preferenceSentenceRE = regexp.MustCompile(`(?i)\b(remember|always|never|from now on|from now|don't ever|do not ever|no longer)\b|(覚えて|必ず|絶対に|今後|これからは|いつも)`)

var sentenceSplitRE = regexp.MustCompile(`[.!?。！？\n]+`)

type memorySuggestion struct {
	Text string `json:"text"`
	Seq  int    `json:"seq"`
}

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

func repeatedCandidate(content string) (string, bool) {
	if len([]rune(content)) < 6 || len([]rune(content)) > 200 {
		return "", false
	}
	if strings.ContainsAny(content, "\r\n") {
		return "", false
	}
	return strings.ToLower(strings.TrimSpace(content)), true
}
