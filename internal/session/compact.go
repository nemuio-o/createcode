package session

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/nemuio-o/createcode/internal/provider"
)

type Compaction struct {
	ThroughSeq int64  `json:"through_seq"`
	Summary    string `json:"summary"`
	CreatedAt  int64  `json:"created_at"`
}

func (s *Store) SaveCompaction(ctx context.Context, sessionID string, c Compaction) error {
	if strings.TrimSpace(c.Summary) == "" {
		return errors.New("compaction summary is required")
	}
	if c.ThroughSeq < 0 {
		return errors.New("compaction through seq must not be negative")
	}
	payload, err := json.Marshal(c)
	if err != nil {
		return err
	}
	_, err = s.AppendEvent(ctx, sessionID, "compaction", string(payload))
	return err
}

func (s *Store) LatestCompaction(ctx context.Context, sessionID string) (*Compaction, error) {
	var payload string
	err := s.db.QueryRowContext(ctx,
		`SELECT payload FROM events WHERE session=? AND type='compaction' ORDER BY id DESC LIMIT 1`,
		sessionID).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var c Compaction
	if err := json.Unmarshal([]byte(payload), &c); err != nil {
		return nil, fmt.Errorf("decode compaction payload: %w", err)
	}
	return &c, nil
}

func (s *Store) HistoryAfterCompaction(ctx context.Context, sessionID string) ([]provider.Message, *Compaction, error) {
	c, err := s.LatestCompaction(ctx, sessionID)
	if err != nil {
		return nil, nil, err
	}
	if c == nil {

		msgs, err := s.History(ctx, sessionID)
		return msgs, nil, err
	}
	msgs, err := s.Messages(ctx, sessionID)
	if err != nil {
		return nil, nil, err
	}
	var out []provider.Message
	if c != nil {
		out = append(out, provider.Message{
			Role:    provider.RoleSystem,
			Content: "Earlier conversation summary:\n" + c.Summary,
		})
	}
	for _, m := range msgs {
		if c != nil && int64(m.Seq) <= c.ThroughSeq {
			continue
		}
		out = append(out, m.Message)
	}
	return out, c, nil
}
