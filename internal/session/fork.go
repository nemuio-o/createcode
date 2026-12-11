package session

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
)

// ForkLink describes one edge of the fork lineage. Seq is the message the
// child was cut at, or -1 when the whole conversation was copied.
type ForkLink struct {
	SessionID string `json:"session_id"`
	Title     string `json:"title"`
	Seq       int    `json:"seq"`
	CreatedAt int64  `json:"created_at"`
}

// Fork copies a session into a new one. With uptoSeq only the messages whose
// seq is at or below that value are copied; without it the whole conversation
// is copied. The copy keeps the source cwd and workspace association, is titled
// "<title> (fork)", and records its lineage.
func (s *Store) Fork(ctx context.Context, sourceID string, uptoSeq *int) (string, error) {
	if strings.TrimSpace(sourceID) == "" {
		return "", fmt.Errorf("session id is required")
	}
	if uptoSeq != nil && *uptoSeq < 0 {
		return "", fmt.Errorf("message seq must be zero or greater")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	sess, err := getSessionFrom(ctx, tx, sourceID)
	if err != nil {
		return "", err
	}
	exp, err := exportSessionFrom(ctx, tx, *sess)
	if err != nil {
		return "", err
	}
	cutSeq := -1
	if uptoSeq != nil {
		// Read through the same transaction: the store uses a single connection.
		rows, err := tx.QueryContext(ctx, `SELECT seq FROM messages WHERE session_id=? ORDER BY seq`, sourceID)
		if err != nil {
			return "", err
		}
		var stored []StoredMessage
		for rows.Next() {
			var seq int
			if err := rows.Scan(&seq); err != nil {
				rows.Close()
				return "", err
			}
			stored = append(stored, StoredMessage{Seq: seq})
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return "", err
		}
		rows.Close()
		applyForkCut(exp, forkCutIndex(exp.Messages, stored, *uptoSeq))
		cutSeq = *uptoSeq
	}
	title := strings.TrimSpace(sess.Title)
	if title == "" {
		title = "Untitled"
	}
	exp.Session.Title = title + " (fork)"
	exp.Session.Pinned = false
	exp.Session.Archived = false
	exp.TrashedAt = nil
	newID, err := importSessionTx(ctx, tx, exp)
	if err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO session_forks(child_id,parent_id,seq,created_at) VALUES(?,?,?,?)`,
		newID, sourceID, cutSeq, nowMillis()); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return newID, nil
}

// ForkLineage returns the fork this session was created from (if any) and the
// forks created directly from it.
func (s *Store) ForkLineage(ctx context.Context, id string) (parent *ForkLink, children []ForkLink, err error) {
	read := func(query string, key string) ([]ForkLink, error) {
		rows, err := s.db.QueryContext(ctx, query, key)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []ForkLink
		for rows.Next() {
			var link ForkLink
			if err := rows.Scan(&link.SessionID, &link.Title, &link.Seq, &link.CreatedAt); err != nil {
				return nil, err
			}
			out = append(out, link)
		}
		return out, rows.Err()
	}
	parents, err := read(`SELECT f.parent_id, COALESCE(s.title,''), f.seq, f.created_at
FROM session_forks f LEFT JOIN sessions s ON s.id=f.parent_id WHERE f.child_id=?`, id)
	if err != nil {
		return nil, nil, err
	}
	if len(parents) > 0 {
		parent = &parents[0]
	}
	children, err = read(`SELECT f.child_id, COALESCE(s.title,''), f.seq, f.created_at
FROM session_forks f LEFT JOIN sessions s ON s.id=f.child_id WHERE f.parent_id=? ORDER BY f.created_at, f.child_id`, id)
	if err != nil {
		return nil, nil, err
	}
	return parent, children, nil
}

// forkCutIndex returns how many leading messages of the export to keep so that
// only messages with Seq <= seq remain. history and stored are the same
// messages in the same order.
func forkCutIndex(history []provider.Message, stored []StoredMessage, seq int) int {
	n := 0
	for i, message := range stored {
		if i >= len(history) || message.Seq > seq {
			break
		}
		n = i + 1
	}
	return n
}

// applyForkCut trims the message-aligned parts of an export to the first n
// messages, dropping references to messages that are no longer copied.
func applyForkCut(exp *Export, n int) {
	if n < 0 {
		n = 0
	}
	if n > len(exp.Messages) {
		n = len(exp.Messages)
	}
	exp.Messages = exp.Messages[:n]
	if len(exp.MessageAttachments) > 0 {
		if len(exp.MessageAttachments) > n {
			exp.MessageAttachments = exp.MessageAttachments[:n]
		}
	}
	if len(exp.MessageCreatedAt) > 0 && len(exp.MessageCreatedAt) > n {
		exp.MessageCreatedAt = exp.MessageCreatedAt[:n]
	}
	inline := exp.InlineImages[:0]
	for _, image := range exp.InlineImages {
		if image.MessageIndex < n {
			inline = append(inline, image)
		}
	}
	exp.InlineImages = inline
	refs := exp.DiffCommentPromptRefs[:0]
	for _, ref := range exp.DiffCommentPromptRefs {
		if ref.MessageIndex < n {
			refs = append(refs, ref)
		}
	}
	exp.DiffCommentPromptRefs = refs
}

func nowMillis() int64 { return time.Now().UnixMilli() }
