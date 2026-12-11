package share

import (
	"fmt"
	"strings"
	"time"
)

// Markdown renders the snapshot as a read-only text/markdown document.
func (s *Snapshot) Markdown() string {
	var b strings.Builder
	title := s.Title
	if strings.TrimSpace(title) == "" {
		title = "Shared session"
	}
	fmt.Fprintf(&b, "# %s\n\n", title)
	fmt.Fprintf(&b, "- Session: `%s`\n", s.SessionID)
	fmt.Fprintf(&b, "- Created: %s\n", formatTime(s.CreatedAt))
	fmt.Fprintf(&b, "- Expires: %s\n\n", formatTime(s.ExpiresAt))

	if len(s.Diff.Files) > 0 {
		b.WriteString("## Changes\n\n")
		for _, file := range s.Diff.Files {
			fmt.Fprintf(&b, "- `%s` (%s)\n", file.Path, file.Status)
		}
		b.WriteString("\n")
	}

	b.WriteString("## Conversation\n\n")
	if len(s.Messages) == 0 {
		b.WriteString("_No messages._\n")
		return b.String()
	}
	for _, msg := range s.Messages {
		fmt.Fprintf(&b, "### %s\n\n", msg.Role)
		if msg.Text != "" {
			b.WriteString(msg.Text)
			if !strings.HasSuffix(msg.Text, "\n") {
				b.WriteString("\n")
			}
			b.WriteString("\n")
		}
		if len(msg.Tools) > 0 {
			fmt.Fprintf(&b, "_Tools: %s_\n\n", strings.Join(msg.Tools, ", "))
		}
	}
	return b.String()
}

func formatTime(ms int64) string {
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}
