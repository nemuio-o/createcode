package session

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/nemuio-o/createcode/internal/provider"
)

// ErrMessageNotFound is returned when editing a message that does not exist.
var ErrMessageNotFound = errors.New("message not found")

// StoredMessage is one message with its position (seq) in a session.
type StoredMessage struct {
	Seq         int                   `json:"Seq"`
	Message     provider.Message      `json:"Message"`
	Attachments []string              `json:"Attachments,omitempty"`
	Meta        *provider.MessageMeta `json:"Meta,omitempty"`
}

// Messages returns a session's messages in order, each with its seq. The seq
// identifies a message for editing (e.g. a stored conversation summary).
func (s *Store) Messages(ctx context.Context, sessionID string) ([]StoredMessage, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT seq,role,content,tool_calls,tool_call_id,name,attachments,meta FROM messages WHERE session_id=? ORDER BY seq`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StoredMessage
	for rows.Next() {
		var sm StoredMessage
		var role, content, toolCalls, toolCallID, name, attachments string
		var meta sql.NullString
		if err := rows.Scan(&sm.Seq, &role, &content, &toolCalls, &toolCallID, &name, &attachments, &meta); err != nil {
			return nil, err
		}
		sm.Message = provider.Message{Role: provider.Role(role), Content: content, ToolCallID: toolCallID, Name: name}
		if attachments != "" {
			if err := json.Unmarshal([]byte(attachments), &sm.Attachments); err != nil {
				return nil, fmt.Errorf("decode attachments: %w", err)
			}
			sm.Message.Attachments = append([]string(nil), sm.Attachments...)
		}
		if toolCalls != "" {
			if err := json.Unmarshal([]byte(toolCalls), &sm.Message.ToolCalls); err != nil {
				return nil, fmt.Errorf("decode tool_calls: %w", err)
			}
		}
		if meta.Valid && meta.String != "" {
			if err := json.Unmarshal([]byte(meta.String), &sm.Meta); err != nil {
				return nil, fmt.Errorf("decode meta: %w", err)
			}
		}
		out = append(out, sm)
	}
	return out, rows.Err()
}

// UpdateMessageContent replaces the content of the message at (sessionID, seq),
// e.g. to edit a stored conversation summary. It returns ErrMessageNotFound when
// no such message exists.
func (s *Store) UpdateMessageContent(ctx context.Context, sessionID string, seq int, content string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE messages SET content=? WHERE session_id=? AND seq=?`, content, sessionID, seq)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrMessageNotFound
	}
	return nil
}
