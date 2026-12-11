package run

import (
	"context"
	"database/sql"
	"strconv"
	"time"
)

// IdemTTL is how long a completed idempotency record is retained.
const IdemTTL = 24 * time.Hour

// IdemRecord is a stored idempotency entry.
type IdemRecord struct {
	ReqHash  string
	Status   string // "pending" while in flight, else the HTTP status number
	Response string
}

// IdemClaim inserts a pending idempotency record, returning claimed=true when
// this caller created it. A false result means a record already exists (the
// caller must inspect it: replay, 422, or 409).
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

// IdemGet returns the record for scope/key, treating an expired record as
// absent (and deleting it).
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

// IdemComplete marks a record finished with the given HTTP status and response
// body.
func (s *Store) IdemComplete(ctx context.Context, scope, key string, httpStatus int, response string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE idempotency SET status=?, response=? WHERE scope=? AND key=?`,
		strconv.Itoa(httpStatus), response, scope, key)
	return err
}

// IdemDelete removes a record (used when the request failed so a retry may run).
func (s *Store) IdemDelete(ctx context.Context, scope, key string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM idempotency WHERE scope=? AND key=?`, scope, key)
	return err
}
