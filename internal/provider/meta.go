package provider

// UncertainReason is one server-known reason an answer may be uncertain. It is
// derived from facts the server already has, never from a model self-assessment.
type UncertainReason struct {
	Code string `json:"code"`
}

// MessageMeta records facts the server knows about a stored message that make an
// answer uncertain or mark a tool result as failed. It is never sent to a model
// provider (Message.Meta is json:"-").
type MessageMeta struct {
	FinishReason string            `json:"finish_reason,omitempty"`
	Uncertain    []UncertainReason `json:"uncertain,omitempty"`
	IsError      bool              `json:"is_error,omitempty"`
	ExitCode     *int              `json:"exit_code,omitempty"`
}

// NormalizeFinishReason maps provider-specific stop reasons to the server's
// uncertain-answer codes. It returns "" for reasons that do not imply an
// uncertain answer (e.g. "stop", "tool_calls", "end_turn").
func NormalizeFinishReason(raw string) (code string) {
	switch raw {
	case "length", "max_tokens", "MAX_TOKENS":
		return "truncated"
	case "content_filter", "SAFETY", "RECITATION", "refusal":
		return "filtered"
	}
	return ""
}
