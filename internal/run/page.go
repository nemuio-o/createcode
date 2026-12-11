package run

import "context"

// ListRunsPage returns recent runs (newest first) with limit/offset paging. A
// limit <= 0 defaults to 100; a negative offset is treated as 0. Ordering is
// stable (time_created DESC, id DESC) so pages do not overlap or skip.
func (s *Store) ListRunsPage(ctx context.Context, limit, offset int) ([]Run, error) {
	return s.listRunsPage(ctx, limit, offset, "", false)
}

func (s *Store) ListRunsPageForSubject(ctx context.Context, limit, offset int, subject string) ([]Run, error) {
	return s.listRunsPage(ctx, limit, offset, subject, true)
}

func (s *Store) listRunsPage(ctx context.Context, limit, offset int, subject string, filterTemporary bool) ([]Run, error) {
	if limit <= 0 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	query := `SELECT ` + runColumns + ` FROM run WHERE kind!='job'`
	args := []any{}
	if filterTemporary {
		query += ` AND (session_id='' OR session_id NOT IN (SELECT session_id FROM temporary_session_operations) OR session_id IN (SELECT session_id FROM temporary_session_operations WHERE owner_subject=?))`
		args = append(args, subject)
	}
	query += ` ORDER BY time_created DESC, id DESC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListJobsPage returns jobs (oldest first) with limit/offset paging and an
// optional status filter. Ordering is stable (created_at ASC, insertion order).
func (s *Store) ListJobsPage(ctx context.Context, status string, limit, offset int) ([]Job, error) {
	return s.listJobsPage(ctx, status, limit, offset, "", false)
}

func (s *Store) ListJobsPageForSubject(ctx context.Context, status string, limit, offset int, subject string) ([]Job, error) {
	return s.listJobsPage(ctx, status, limit, offset, subject, true)
}

func (s *Store) listJobsPage(ctx context.Context, status string, limit, offset int, subject string, filterTemporary bool) ([]Job, error) {
	if limit <= 0 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	query := `SELECT id,session_id,prompt,mode,cwd,status,error,time_created,time_updated,COALESCE(time_ended,0) FROM run WHERE kind='job'`
	var args []any
	if status != "" {
		query += ` AND status=?`
		args = append(args, jobToRunStatus(status))
	}
	if filterTemporary {
		query += ` AND (session_id='' OR session_id NOT IN (SELECT session_id FROM temporary_session_operations) OR session_id IN (SELECT session_id FROM temporary_session_operations WHERE owner_subject=?))`
		args = append(args, subject)
	}
	query += ` ORDER BY time_created, rowid LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Job
	for rows.Next() {
		var j Job
		var runStatus string
		var updated, ended int64
		if err := rows.Scan(&j.ID, &j.SessionID, &j.Prompt, &j.Mode, &j.CWD, &runStatus, &j.Error, &j.CreatedAt, &updated, &ended); err != nil {
			return nil, err
		}
		j.Status = runToJobStatus(runStatus)
		j.FinishedAt = ended
		if runStatus != StatusPending {
			j.StartedAt = updated
		}
		out = append(out, j)
	}
	return out, rows.Err()
}
