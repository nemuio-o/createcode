package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/agentdef"
	"github.com/nemuio-o/createcode/internal/agentrun"
	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/memory"
	modelcatalog "github.com/nemuio-o/createcode/internal/model"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/providerpreset"
	"github.com/nemuio-o/createcode/internal/session"
	"github.com/nemuio-o/createcode/internal/skill"
	"github.com/nemuio-o/createcode/internal/tool"
)

type contextPart struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Path   string `json:"path,omitempty"`
	Text   string `json:"text"`
	Tokens int    `json:"tokens"`
}

type contextResponse struct {
	SessionID    string `json:"sessionID"`
	MessageCount int    `json:"messageCount"`
	TotalTokens  int    `json:"totalTokens"`
	// HistoryTokens estimates the conversation the next run starts with (after compaction).
	HistoryTokens int `json:"historyTokens"`
	// Model and WindowTokens describe the model the next run would use. WindowKnown is
	// false when the size is only the fallback for a model CreateCode does not know.
	Model        string        `json:"model"`
	WindowTokens int           `json:"windowTokens"`
	WindowKnown  bool          `json:"windowKnown"`
	Parts        []contextPart `json:"parts"`
}

func estimateContextTokens(text string) int {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0
	}
	runes := len([]rune(text))
	if runes < 4 {
		return 1
	}
	return (runes + 3) / 4
}

func (s *server) handleSessionContext(w http.ResponseWriter, r *http.Request) {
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
	history, _, err := s.st.HistoryAfterCompaction(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "read failed", "the session history could not be read")
		return
	}
	root := strings.TrimSpace(sess.CWD)
	if root == "" {
		root = workspaceRoot(r)
	}
	cfg := config.ResolveProfileFor(sess.CWD, "")
	resolved := resolveModelChoice(cfg.Model, "", sess.Model, "", os.Getenv("CREATECODE_MODEL"))
	window, windowKnown := modelcatalog.KnownContextWindow(resolved.Model)
	parts := buildContextParts(root, id, sess, messages)
	total := 0
	for _, part := range parts {
		total += part.Tokens
	}
	writeJSON(w, http.StatusOK, contextResponse{
		SessionID:     id,
		MessageCount:  len(messages),
		TotalTokens:   total,
		HistoryTokens: agent.EstimateHistoryTokens(history),
		Model:         providerpreset.Plain(cfg, resolved.Model),
		WindowTokens:  window,
		WindowKnown:   windowKnown,
		Parts:         parts,
	})
}

func buildContextParts(root, sessionID string, sess *session.Session, messages []session.StoredMessage) []contextPart {
	parts := []contextPart{}
	add := func(kind, name, path, text string) {
		text = tool.MaskSecrets(strings.TrimSpace(text))
		if text == "" {
			return
		}
		parts = append(parts, contextPart{Kind: kind, Name: name, Path: path, Text: text, Tokens: estimateContextTokens(text)})
	}

	mode, err := agent.NormalizeMode(sess.Mode)
	if err != nil || strings.TrimSpace(mode) == "" {
		mode = agent.ModePlan
	}
	add("system", "Mode instructions", "", agent.ModePrompt(mode))

	for _, source := range agentrun.InstructionFiles(root) {
		label, err := filepath.Rel(root, source.Path)
		if err != nil {
			label = source.Path
		}
		add("rules", filepath.ToSlash(label), source.Path, source.Text)
	}

	if notes := memory.FormatForPrompt(root, sessionID); strings.TrimSpace(notes) != "" {
		add("memory", "Memory", "", notes)
	}

	for _, discovered := range skill.DiscoverWorkspace(root) {
		text := strings.TrimSpace(discovered.Description)
		if body := strings.TrimSpace(discovered.Body); body != "" {
			if text != "" {
				text += "\n\n"
			}
			text += body
		}
		add("skill", discovered.Name, discovered.Path, text)
	}

	for _, name := range agentNames(root) {
		definition, err := agentdef.Load(root, name)
		if err != nil {
			continue
		}
		text := strings.TrimSpace(definition.Description)
		if system := strings.TrimSpace(definition.System); system != "" {
			if text != "" {
				text += "\n\n"
			}
			text += system
		}
		add("agent", name, "", text)
	}
	for _, definition := range agentdef.ListPlugins(root) {
		add("agent", definition.Name, "", strings.TrimSpace(definition.Description+"\n\n"+definition.System))
	}

	if registry := contextToolRegistry(root); registry != nil {
		names := make([]string, 0, len(registry.All()))
		for _, t := range registry.All() {
			names = append(names, t.Name())
		}
		add("tools", "Tools", "", strings.Join(names, ", "))
	}

	for _, attachment := range lastTurnAttachments(messages) {
		add("attachment", filepath.Base(attachment), attachment, "Attached file: "+attachment)
	}
	return parts
}

func agentNames(root string) []string {
	names, err := agentdef.List(root)
	if err != nil {
		return nil
	}
	return names
}

func contextToolRegistry(root string) *tool.Registry {
	if strings.TrimSpace(root) == "" {
		return nil
	}
	ws, err := tool.NewWorkspace(root)
	if err != nil {
		return nil
	}
	registry := tool.DefaultRegistry(ws)
	registry.Add(&tool.PlanTool{})
	registry.Add(&tool.PlanWriteTool{WS: ws})
	return registry
}

func lastTurnAttachments(messages []session.StoredMessage) []string {
	for i := len(messages) - 1; i >= 0; i-- {
		message := messages[i]
		if message.Message.Role != provider.RoleUser {
			continue
		}
		if len(message.Message.Attachments) > 0 {
			return append([]string(nil), message.Message.Attachments...)
		}
		return nil
	}
	return nil
}
