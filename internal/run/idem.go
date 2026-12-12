package run

import (
	"context"
	"database/sql"
	"strconv"
	"time"
)

const IdemTTL = 24 * time.Hour

type IdemRecord struct {
	ReqHash  string
	Status   string
	Response string
}

func (s *Store) IdemClaim(ctx context.Context, scope, key, reqHash string, now int64) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO idempotency(scope,key,req_hash,status,created_at,expires_at) VALUES(?,?,?,?,?,?)`,
		scope, key, reqHash, StatusPending, now, now+IdemTTL.Milliseconds())
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

func (s *Store) IdemGet(ctx context.Context, scope, key string, now int64) (*IdemRecord, error) {
	var rec IdemRecord
	var expiresAt int64
	err := s.db.QueryRowContext(ctx,
		`SELECT req_hash,status,response,expires_at FROM idempotency WHERE scope=? AND key=?`,
		scope, key).Scan(&rec.ReqHash, &rec.Status, &rec.Response, &expiresAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if expiresAt > 0 && expiresAt < now {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM idempotency WHERE scope=? AND key=?`, scope, key)
		return nil, nil
	}
	return &rec, nil
}

func (s *Store) IdemComplete(ctx context.Context, scope, key string, httpStatus int, response string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE idempotency SET status=?, response=? WHERE scope=? AND key=?`,
		strconv.Itoa(httpStatus), response, scope, key)
	return err
}

func (s *Store) IdemDelete(ctx context.Context, scope, key string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM idempotency WHERE scope=? AND key=?`, scope, key)
	return err
}
