package provider

type UncertainReason struct {
	Code string `json:"code"`
}

type MessageMeta struct {
	FinishReason string            `json:"finish_reason,omitempty"`
	Uncertain    []UncertainReason `json:"uncertain,omitempty"`
	IsError      bool              `json:"is_error,omitempty"`
	ExitCode     *int              `json:"exit_code,omitempty"`
}

func NormalizeFinishReason(raw string) (code string) {
	switch raw {
	case "length", "max_tokens", "MAX_TOKENS":
		return "truncated"
	case "content_filter", "SAFETY", "RECITATION", "refusal":
		return "filtered"
	}
	return ""
}
