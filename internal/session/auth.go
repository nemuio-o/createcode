package session

import (
	"context"
	"database/sql"
	"time"
)

func (s *Store) SeedAPIToken(ctx context.Context, subject, scopes, secretHash string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO api_tokens(subject,scopes,secret_hash,created_at) VALUES(?,?,?,?)
		 ON CONFLICT(subject) DO UPDATE SET scopes=excluded.scopes, secret_hash=excluded.secret_hash, revoked_at=0`,
		subject, scopes, secretHash, time.Now().UnixMilli())
	return err
}

func (s *Store) LookupAPIToken(ctx context.Context, secretHash string) (subject, scopes string, ok bool, err error) {
	err = s.db.QueryRowContext(ctx,
		`SELECT subject,scopes FROM api_tokens WHERE secret_hash=? AND revoked_at=0`, secretHash).
		Scan(&subject, &scopes)
	if err == sql.ErrNoRows {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, err
	}
	return subject, scopes, true, nil
}

func (s *Store) RevokeAPIToken(ctx context.Context, subject string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE api_tokens SET revoked_at=? WHERE subject=?`, time.Now().UnixMilli(), subject)
	return err
}
