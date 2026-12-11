package session

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"
)

// ErrPushSubscriptionLimit is returned when the stored subscription cap is
// reached.
var ErrPushSubscriptionLimit = errors.New("push subscription limit reached")

// MaxPushSubscriptions is the number of stored devices allowed per store.
const MaxPushSubscriptions = 32

// PushSubscription is one stored browser push subscription. Endpoint and keys
// are secrets: callers must not expose them in list responses or logs.
type PushSubscription struct {
	ID            string `json:"id"`
	Endpoint      string `json:"endpoint"`
	P256DH        string `json:"p256dh"`
	Auth          string `json:"auth"`
	Origin        string `json:"origin"`
	Label         string `json:"label"`
	CreatedAt     int64  `json:"created_at"`
	LastSuccessAt int64  `json:"last_success_at"`
	Failures      int    `json:"failures"`
}

const pushSubscriptionTable = `CREATE TABLE IF NOT EXISTS push_subscriptions (
  id              TEXT PRIMARY KEY,
  endpoint        TEXT NOT NULL UNIQUE,
  p256dh          TEXT NOT NULL,
  auth            TEXT NOT NULL,
  origin          TEXT NOT NULL,
  label           TEXT NOT NULL DEFAULT '',
  created_at      INTEGER NOT NULL,
  last_success_at INTEGER NOT NULL DEFAULT 0,
  failures        INTEGER NOT NULL DEFAULT 0)`

// UpsertPushSubscription inserts or refreshes a subscription keyed by endpoint.
// It returns the stored id and whether the endpoint already existed.
func (s *Store) UpsertPushSubscription(ctx context.Context, sub PushSubscription) (string, bool, error) {
	if err := validatePushSubscription(sub); err != nil {
		return "", false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback()

	var existing string
	err = tx.QueryRowContext(ctx, `SELECT id FROM push_subscriptions WHERE endpoint=?`, sub.Endpoint).Scan(&existing)
	switch {
	case err == nil:
		if _, err := tx.ExecContext(ctx,
			`UPDATE push_subscriptions SET p256dh=?, auth=?, origin=?, label=? WHERE id=?`,
			sub.P256DH, sub.Auth, sub.Origin, sub.Label, existing); err != nil {
			return "", false, err
		}
		if err := tx.Commit(); err != nil {
			return "", false, err
		}
		return existing, true, nil
	case !errors.Is(err, sql.ErrNoRows):
		return "", false, err
	}

	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM push_subscriptions`).Scan(&count); err != nil {
		return "", false, err
	}
	if count >= MaxPushSubscriptions {
		return "", false, ErrPushSubscriptionLimit
	}
	id := "ps_" + randomPushID()
	createdAt := sub.CreatedAt
	if createdAt <= 0 {
		createdAt = time.Now().UnixMilli()
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO push_subscriptions(id,endpoint,p256dh,auth,origin,label,created_at,last_success_at,failures) VALUES(?,?,?,?,?,?,?,0,0)`,
		id, sub.Endpoint, sub.P256DH, sub.Auth, sub.Origin, sub.Label, createdAt); err != nil {
		return "", false, err
	}
	if err := tx.Commit(); err != nil {
		return "", false, err
	}
	return id, false, nil
}

// ListPushSubscriptions returns every stored subscription, newest first.
func (s *Store) ListPushSubscriptions(ctx context.Context) ([]PushSubscription, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id,endpoint,p256dh,auth,origin,label,created_at,last_success_at,failures FROM push_subscriptions ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PushSubscription
	for rows.Next() {
		var sub PushSubscription
		if err := rows.Scan(&sub.ID, &sub.Endpoint, &sub.P256DH, &sub.Auth, &sub.Origin, &sub.Label, &sub.CreatedAt, &sub.LastSuccessAt, &sub.Failures); err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

// DeletePushSubscription removes one subscription. It reports whether a row was
// deleted.
func (s *Store) DeletePushSubscription(ctx context.Context, id string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE id=?`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// DeletePushSubscriptionByEndpoint removes the subscription for an endpoint.
func (s *Store) DeletePushSubscriptionByEndpoint(ctx context.Context, endpoint string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE endpoint=?`, endpoint)
	return err
}

// MarkPushResult records delivery success or failure. Five consecutive failures
// remove the subscription.
func (s *Store) MarkPushResult(ctx context.Context, id string, ok bool, now int64) error {
	if ok {
		_, err := s.db.ExecContext(ctx,
			`UPDATE push_subscriptions SET last_success_at=?, failures=0 WHERE id=?`, now, id)
		return err
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE push_subscriptions SET failures=failures+1 WHERE id=?`, id); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM push_subscriptions WHERE id=? AND failures>=5`, id)
	return err
}

func validatePushSubscription(sub PushSubscription) error {
	if sub.Endpoint == "" {
		return errors.New("push subscription endpoint is required")
	}
	p256dh, err := base64.RawURLEncoding.DecodeString(sub.P256DH)
	if err != nil || len(p256dh) != 65 {
		return errors.New("push subscription p256dh must be a 65-byte uncompressed P-256 point")
	}
	if _, err := ecdh.P256().NewPublicKey(p256dh); err != nil {
		return errors.New("push subscription p256dh is not a valid P-256 point")
	}
	auth, err := base64.RawURLEncoding.DecodeString(sub.Auth)
	if err != nil || len(auth) != 16 {
		return errors.New("push subscription auth must be 16 bytes")
	}
	return nil
}

func randomPushID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return hex.EncodeToString([]byte(time.Now().Format("20060102150405.000000000")))
	}
	return hex.EncodeToString(b)
}
