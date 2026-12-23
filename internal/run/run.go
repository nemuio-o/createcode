package run

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/nemuio-o/createcode/internal/migrate"
)

const defaultLeaseMs = 30 * 60 * 1000

const pendingTTLms = 10 * 60 * 1000

const (
	StatusPending     = "pending"
	StatusRunning     = "running"
	StatusCompleted   = "completed"
	StatusFailed      = "failed"
	StatusCancelled   = "cancelled"
	StatusInterrupted = "interrupted_unknown"
)

const KindJob = "job"

var (
	ErrResumeIneligible  = errors.New("run is not eligible for resume")
	ErrResumeAlreadyUsed = errors.New("run has already been resumed")
	ErrSessionRunActive  = errors.New("session already has an active run")
)

func jobToRunStatus(jobStatus string) string {
	switch jobStatus {
	case JobQueued:
		return StatusPending
	case JobRunning:
		return StatusRunning
	case JobDone:
		return StatusCompleted
	case JobFailed:
		return StatusFailed
	case JobCancelled:
		return StatusCancelled
	default:
		return jobStatus
	}
}

func runToJobStatus(runStatus string) string {
	switch runStatus {
	case StatusPending:
		return JobQueued
	case StatusCompleted:
		return JobDone
	default:
		return runStatus
	}
}

const (
	JobQueued    = "queued"
	JobRunning   = "running"
	JobDone      = "done"
	JobFailed    = "failed"
	JobCancelled = "cancelled"
)

type Store struct{ db *sql.DB }

type Unknown struct {
	RunID     string
	SessionID string
	Status    string
	Tools     []string
}

func New(db *sql.DB) (*Store, error) {
	s := &Store{db: db}
	if err := s.migrate(context.Background()); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) migrate(ctx context.Context) error {
	const schema = `
CREATE TABLE IF NOT EXISTS run (
  id            TEXT PRIMARY KEY,
  session_id    TEXT NOT NULL,
  parent_run_id TEXT NOT NULL DEFAULT '',
  status        TEXT NOT NULL,
  time_created  INTEGER NOT NULL,
  time_updated  INTEGER NOT NULL,
  time_ended    INTEGER
);
CREATE TABLE IF NOT EXISTS process_lease (
  id         TEXT PRIMARY KEY,
  run_id     TEXT NOT NULL,
  pid        INTEGER NOT NULL,
  host       TEXT NOT NULL,
  expires_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS tool_intent (
  id         TEXT PRIMARY KEY,
  run_id     TEXT NOT NULL,
  session_id TEXT NOT NULL,
  tool       TEXT NOT NULL,
  started_at INTEGER NOT NULL,
  outcome    TEXT,
  ended_at   INTEGER
);
CREATE TABLE IF NOT EXISTS run_stop (
  run_id       TEXT PRIMARY KEY,
  requested_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS run_status_idx ON run(status);
CREATE INDEX IF NOT EXISTS lease_run_idx ON process_lease(run_id);
CREATE INDEX IF NOT EXISTS intent_run_idx ON tool_intent(run_id);
CREATE TABLE IF NOT EXISTS run_resume (
  source_run_id  TEXT PRIMARY KEY,
  resumed_run_id TEXT NOT NULL UNIQUE,
  created_at     INTEGER NOT NULL
);
`
	if _, err := s.db.ExecContext(ctx, schema); err != nil {
		return err
	}
	return migrate.Apply(ctx, s.db, runMigrations(), false)
}

func runMigrations() []migrate.Step {
	addCols := func(version int, name, table string, cols [][2]string) migrate.Step {
		return migrate.Step{Version: version, Name: name, Run: func(ctx context.Context, r migrate.Runner) error {
			for _, c := range cols {
				if err := migrate.AddColumn(ctx, r, table, c[0], c[1]); err != nil {
					return err
				}
			}
			return nil
		}}
	}
	return []migrate.Step{
		addCols(50, "run columns", "run", [][2]string{
			{"goal", "goal TEXT NOT NULL DEFAULT ''"},
			{"done_cmd", "done_cmd TEXT NOT NULL DEFAULT ''"},
			{"max_turns", "max_turns INTEGER NOT NULL DEFAULT 0"},
			{"turns", "turns INTEGER NOT NULL DEFAULT 0"},
			{"stop_reason", "stop_reason TEXT NOT NULL DEFAULT ''"},
			{"parent_run_id", "parent_run_id TEXT NOT NULL DEFAULT ''"},
			{"prompt", "prompt TEXT NOT NULL DEFAULT ''"},
			{"mode", "mode TEXT NOT NULL DEFAULT ''"},
			{"cwd", "cwd TEXT NOT NULL DEFAULT ''"},
			{"error", "error TEXT NOT NULL DEFAULT ''"},
			{"kind", "kind TEXT NOT NULL DEFAULT 'agent'"},
			{"response", "response TEXT NOT NULL DEFAULT ''"},
		}),
		addCols(51, "job columns", "job", [][2]string{
			{"cwd", "cwd TEXT NOT NULL DEFAULT ''"},
		}),
		addCols(52, "tool_intent.actor", "tool_intent", [][2]string{
			{"actor", "actor TEXT NOT NULL DEFAULT ''"},
		}),
		{Version: 53, Name: "job->run backfill", Run: func(ctx context.Context, r migrate.Runner) error {

			has, err := migrate.TableExists(ctx, r, "job")
			if err != nil || !has {
				return err
			}
			_, err = r.ExecContext(ctx, `INSERT OR IGNORE INTO run(id,session_id,parent_run_id,status,kind,prompt,mode,cwd,time_created,time_updated)
				SELECT id, session_id, '', CASE status WHEN 'queued' THEN 'pending' WHEN 'done' THEN 'completed' ELSE status END, 'job', prompt, mode, cwd, created_at, COALESCE(finished_at, created_at) FROM job`)
			return err
		}},
		{Version: 54, Name: "idempotency table", Run: func(ctx context.Context, r migrate.Runner) error {

			return migrate.CreateTable(ctx, r, `CREATE TABLE IF NOT EXISTS idempotency (
  scope      TEXT NOT NULL,
  key        TEXT NOT NULL,
  req_hash   TEXT NOT NULL DEFAULT '',
  run_id     TEXT NOT NULL DEFAULT '',
  status     TEXT NOT NULL DEFAULT '',
  response   TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL DEFAULT 0,
  expires_at INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (scope, key))`)
		}},
		addCols(55, "run Agent attribution", "run", [][2]string{
			{"agent_name", "agent_name TEXT NOT NULL DEFAULT ''"},
		}),
		addCols(56, "run reasoning effort", "run", [][2]string{
			{"effort", "effort TEXT NOT NULL DEFAULT ''"},
		}),
		addCols(57, "run wall-clock timeout", "run", [][2]string{
			{"timeout_ms", "timeout_ms INTEGER NOT NULL DEFAULT 0"},
		}),
		{Version: 58, Name: "run_retry table", Run: func(ctx context.Context, r migrate.Runner) error {
			return migrate.CreateTable(ctx, r, `CREATE TABLE IF NOT EXISTS run_retry (
  source_run_id  TEXT PRIMARY KEY,
  retried_run_id TEXT NOT NULL,
  created_at     INTEGER NOT NULL
)`)
		}},

		{Version: 99, Name: "drop job", Manual: true, Run: func(ctx context.Context, r migrate.Runner) error {
			_, err := r.ExecContext(ctx, `DROP TABLE IF EXISTS job`)
			return err
		}},
	}
}

func ApplyManualMigrations(ctx context.Context, db *sql.DB) error {
	return migrate.Apply(ctx, db, runMigrations(), true)
}

func newID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

func (s *Store) Begin(ctx context.Context, sessionID string) (runID, leaseID string, err error) {
	return s.begin(ctx, sessionID, "")
}

func (s *Store) BeginChild(ctx context.Context, sessionID, parentRunID string) (runID, leaseID string, err error) {
	return s.begin(ctx, sessionID, parentRunID)
}

func (s *Store) AdmitRun(ctx context.Context, sessionID, prompt, mode, cwd, idemScope, idemKey, reqHash string) (string, error) {
	return s.AdmitRunWithAgent(ctx, sessionID, prompt, mode, cwd, "", idemScope, idemKey, reqHash)
}

func (s *Store) AdmitRunWithAgent(ctx context.Context, sessionID, prompt, mode, cwd, agentName, idemScope, idemKey, reqHash string) (string, error) {
	runID := newID("run")
	now := time.Now().UnixMilli()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO run(id,session_id,parent_run_id,status,kind,prompt,mode,cwd,agent_name,time_created,time_updated) VALUES(?,?,'',?,?,?,?,?,?,?,?)`,
		runID, sessionID, StatusPending, "agent", prompt, mode, cwd, agentName, now, now); err != nil {
		return "", err
	}
	if idemKey != "" {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO idempotency(scope,key,req_hash,run_id,status,created_at,expires_at) VALUES(?,?,?,?,?,?,?)`,
			idemScope, idemKey, reqHash, runID, StatusPending, now, now+24*3600*1000); err != nil {
			return "", err
		}
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return runID, nil
}

func (s *Store) AdmitResumeRun(ctx context.Context, sourceRunID, prompt, cwd, mode string, maxTurns int) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	parent, err := scanRun(tx.QueryRowContext(ctx, `SELECT `+runColumns+` FROM run WHERE id=?`, sourceRunID))
	if err == sql.ErrNoRows {
		return "", fmt.Errorf("run %s not found", sourceRunID)
	}
	if err != nil {
		return "", err
	}
	if parent.Kind != "agent" || parent.Status != StatusFailed || parent.StopReason != "max-turns" ||
		parent.Goal == "" || parent.DoneCmd == "" || maxTurns < 1 {
		return "", ErrResumeIneligible
	}
	var openIntents int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM tool_intent WHERE run_id=? AND outcome IS NULL`, sourceRunID).Scan(&openIntents); err != nil {
		return "", err
	}
	if openIntents != 0 {
		return "", ErrResumeIneligible
	}
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM process_lease WHERE run_id=?) OR EXISTS(SELECT 1 FROM run_stop WHERE run_id=?)`, sourceRunID, sourceRunID).Scan(&exists); err != nil {
		return "", err
	}
	if exists != 0 {
		return "", ErrResumeIneligible
	}
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM run_resume WHERE source_run_id=?)`, sourceRunID).Scan(&exists); err != nil {
		return "", err
	}
	if exists != 0 {
		return "", ErrResumeAlreadyUsed
	}
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM run WHERE session_id=? AND status IN (?,?))`, parent.SessionID, StatusPending, StatusRunning).Scan(&exists); err != nil {
		return "", err
	}
	if exists != 0 {
		return "", ErrSessionRunActive
	}

	runID := newID("run")
	now := time.Now().UnixMilli()
	if mode == "" {
		mode = parent.Mode
	}
	if cwd == "" {
		cwd = parent.CWD
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO run(id,session_id,parent_run_id,status,kind,prompt,mode,cwd,agent_name,goal,done_cmd,max_turns,time_created,time_updated)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, runID, parent.SessionID, sourceRunID, StatusPending, "agent", prompt, mode, cwd, parent.AgentName, parent.Goal, parent.DoneCmd, maxTurns, now, now); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO run_resume(source_run_id,resumed_run_id,created_at) VALUES(?,?,?)`, sourceRunID, runID, now); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return runID, nil
}

func (s *Store) Adopt(ctx context.Context, runID string) (leaseID string, err error) {
	now := time.Now().UnixMilli()
	host, _ := os.Hostname()
	leaseID = newID("lease")
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE run SET status=?, time_updated=? WHERE id=? AND status=?`,
		StatusRunning, now, runID, StatusPending)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", fmt.Errorf("run %s is not admittable (missing or terminal)", runID)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM process_lease WHERE run_id=?`, runID); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO process_lease(id,run_id,pid,host,expires_at) VALUES(?,?,?,?,?)`,
		leaseID, runID, os.Getpid(), host, now+defaultLeaseMs); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return leaseID, nil
}

func (s *Store) SetRunResponse(ctx context.Context, runID, response string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE run SET response=?, time_updated=? WHERE id=?`,
		response, time.Now().UnixMilli(), runID)
	return err
}

func (s *Store) SetRunError(ctx context.Context, runID, errMsg string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE run SET error=?, time_updated=? WHERE id=?`,
		errMsg, time.Now().UnixMilli(), runID)
	return err
}

func (s *Store) SetRunTimeout(ctx context.Context, runID string, timeoutMS int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE run SET timeout_ms=?, time_updated=? WHERE id=?`,
		timeoutMS, time.Now().UnixMilli(), runID)
	return err
}

func (s *Store) SetRunResponseOwned(ctx context.Context, runID, leaseID, response string) error {
	return s.updateOwnedRun(ctx, runID, leaseID, `response=?`, response)
}

func (s *Store) SetRunErrorOwned(ctx context.Context, runID, leaseID, errMsg string) error {
	return s.updateOwnedRun(ctx, runID, leaseID, `error=?`, errMsg)
}

func (s *Store) updateOwnedRun(ctx context.Context, runID, leaseID, assignment, value string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE run SET `+assignment+`, time_updated=?
		WHERE id=? AND status=? AND EXISTS (SELECT 1 FROM process_lease WHERE id=? AND run_id=?)`,
		value, time.Now().UnixMilli(), runID, StatusRunning, leaseID, runID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return fmt.Errorf("run %s lease is not owned", runID)
	}
	return nil
}

func (s *Store) begin(ctx context.Context, sessionID, parentRunID string) (runID, leaseID string, err error) {
	runID = newID("run")
	leaseID = newID("lease")
	now := time.Now().UnixMilli()
	host, _ := os.Hostname()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", "", err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO run(id,session_id,parent_run_id,status,kind,time_created,time_updated) VALUES(?,?,?,?,?,?,?)`,
		runID, sessionID, parentRunID, "running", "agent", now, now); err != nil {
		return "", "", err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO process_lease(id,run_id,pid,host,expires_at) VALUES(?,?,?,?,?)`,
		leaseID, runID, os.Getpid(), host, now+defaultLeaseMs); err != nil {
		return "", "", err
	}
	if err = tx.Commit(); err != nil {
		return "", "", err
	}
	return runID, leaseID, nil
}

type actorKey struct{}

func ContextWithActor(ctx context.Context, actor string) context.Context {
	return context.WithValue(ctx, actorKey{}, actor)
}

func ActorFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(actorKey{}).(string); ok {
		return v
	}
	return ""
}

func (s *Store) Intent(ctx context.Context, runID, sessionID, tool string) (string, error) {
	intentID := newID("intent")
	_, err := s.db.ExecContext(ctx, `INSERT INTO tool_intent(id,run_id,session_id,tool,actor,started_at) VALUES(?,?,?,?,?,?)`,
		intentID, runID, sessionID, tool, ActorFromContext(ctx), time.Now().UnixMilli())
	return intentID, err
}

func (s *Store) Outcome(ctx context.Context, intentID, outcome string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE tool_intent SET outcome=?, ended_at=? WHERE id=?`,
		outcome, time.Now().UnixMilli(), intentID)
	return err
}

func (s *Store) IntentOwned(ctx context.Context, runID, leaseID, sessionID, tool string) (string, error) {
	intentID := newID("intent")
	res, err := s.db.ExecContext(ctx, `INSERT INTO tool_intent(id,run_id,session_id,tool,actor,started_at)
		SELECT ?,?,?,?,?,? WHERE EXISTS (
			SELECT 1 FROM run JOIN process_lease ON process_lease.run_id=run.id
			WHERE run.id=? AND run.status=? AND process_lease.id=?
		)`,
		intentID, runID, sessionID, tool, ActorFromContext(ctx), time.Now().UnixMilli(), runID, StatusRunning, leaseID)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return "", fmt.Errorf("run %s lease is not owned", runID)
	}
	return intentID, nil
}

func (s *Store) OutcomeOwned(ctx context.Context, runID, leaseID, intentID, outcome string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE tool_intent SET outcome=?, ended_at=?
		WHERE id=? AND run_id=? AND EXISTS (
			SELECT 1 FROM run JOIN process_lease ON process_lease.run_id=run.id
			WHERE run.id=? AND run.status=? AND process_lease.id=?
		)`,
		outcome, time.Now().UnixMilli(), intentID, runID, runID, StatusRunning, leaseID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return fmt.Errorf("run %s lease is not owned", runID)
	}
	return nil
}

func (s *Store) MarkUnknownOwned(ctx context.Context, runID, leaseID string) error {
	now := time.Now().UnixMilli()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE run SET status=?, time_updated=?, time_ended=?
		WHERE id=? AND status=? AND EXISTS (SELECT 1 FROM process_lease WHERE id=? AND run_id=?)`,
		StatusInterrupted, now, now, runID, StatusRunning, leaseID, runID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return fmt.Errorf("run %s lease is not owned", runID)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE tool_intent SET outcome=?, ended_at=? WHERE run_id=? AND outcome IS NULL`, StatusInterrupted, now, runID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM process_lease WHERE id=? AND run_id=?`, leaseID, runID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM run_stop WHERE run_id=?`, runID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Finish(ctx context.Context, runID, status string) error {
	now := time.Now().UnixMilli()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE run SET status=?, time_updated=?, time_ended=? WHERE id=?`, status, now, now, runID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM process_lease WHERE run_id=?`, runID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM run_stop WHERE run_id=?`, runID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) CancelPendingAgentRun(ctx context.Context, runID, errMsg string) error {
	return s.endPendingAgentRun(ctx, runID, StatusCancelled, errMsg)
}

// FailPendingAgentRun ends a run that could not start, so it does not wait forever.
func (s *Store) FailPendingAgentRun(ctx context.Context, runID, errMsg string) error {
	return s.endPendingAgentRun(ctx, runID, StatusFailed, errMsg)
}

func (s *Store) endPendingAgentRun(ctx context.Context, runID, status, errMsg string) error {
	now := time.Now().UnixMilli()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE run SET status=?, error=?, time_updated=?, time_ended=?
		WHERE id=? AND status=? AND COALESCE(kind,'agent')<>'job'`,
		status, errMsg, now, now, runID, StatusPending)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return fmt.Errorf("run %s is not a pending agent run", runID)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM process_lease WHERE run_id=?`, runID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM run_stop WHERE run_id=?`, runID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) FinishOwned(ctx context.Context, runID, leaseID, status string) error {
	now := time.Now().UnixMilli()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE run SET status=?, time_updated=?, time_ended=?
		WHERE id=? AND status=? AND EXISTS (SELECT 1 FROM process_lease WHERE id=? AND run_id=?)`,
		status, now, now, runID, StatusRunning, leaseID, runID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return fmt.Errorf("run %s lease is not owned", runID)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM process_lease WHERE id=? AND run_id=?`, leaseID, runID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM run_stop WHERE run_id=?`, runID); err != nil {
		return err
	}
	return tx.Commit()
}

// ReconcileSession ends the running runs of one session that have no live lease. The runs of other
// sessions stay as they are: a long run in this process can have a lease that has expired.
func (s *Store) ReconcileSession(ctx context.Context, sessionID string, now int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE run SET status='interrupted_unknown', time_updated=?, time_ended=?
		WHERE session_id=? AND status='running' AND kind!='job'
		AND id NOT IN (SELECT run_id FROM process_lease WHERE expires_at >= ?)`, now, now, sessionID, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE tool_intent SET outcome='interrupted_unknown', ended_at=?
		WHERE outcome IS NULL AND run_id IN (SELECT id FROM run WHERE session_id=? AND status='interrupted_unknown')`, now, sessionID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Reconcile(ctx context.Context, now int64) (runs, intents int, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `SELECT id FROM run WHERE status='running' AND kind!='job'`)
	if err != nil {
		return 0, 0, err
	}
	var runningIDs []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return 0, 0, err
		}
		runningIDs = append(runningIDs, id)
	}
	rows.Close()

	live := map[string]bool{}
	lrows, err := tx.QueryContext(ctx, `SELECT run_id FROM process_lease WHERE expires_at >= ?`, now)
	if err != nil {
		return 0, 0, err
	}
	for lrows.Next() {
		var id string
		if err = lrows.Scan(&id); err != nil {
			lrows.Close()
			return 0, 0, err
		}
		live[id] = true
	}
	lrows.Close()

	for _, id := range runningIDs {
		if live[id] {
			continue
		}
		if _, err = tx.ExecContext(ctx, `UPDATE run SET status='interrupted_unknown', time_updated=?, time_ended=? WHERE id=?`, now, now, id); err != nil {
			return 0, 0, err
		}
		runs++
	}

	pres, err := tx.ExecContext(ctx, `UPDATE run SET status='interrupted_unknown', time_updated=?, time_ended=? WHERE status=? AND kind!='job' AND time_created < ?`,
		now, now, StatusPending, now-pendingTTLms)
	if err != nil {
		return 0, 0, err
	}
	if n, _ := pres.RowsAffected(); n > 0 {
		runs += int(n)
	}

	res, err := tx.ExecContext(ctx, `UPDATE tool_intent SET outcome='interrupted_unknown', ended_at=?
		WHERE outcome IS NULL AND run_id IN (SELECT id FROM run WHERE status='interrupted_unknown')`, now)
	if err != nil {
		return 0, 0, err
	}
	n, _ := res.RowsAffected()
	intents = int(n)

	if err = tx.Commit(); err != nil {
		return 0, 0, err
	}
	return runs, intents, nil
}

func (s *Store) ListUnknown(ctx context.Context) ([]Unknown, error) {
	return s.listUnknown(ctx, 0)
}

func (s *Store) ListUnknownSince(ctx context.Context, sinceMs int64) ([]Unknown, error) {
	return s.listUnknown(ctx, sinceMs)
}

func (s *Store) listUnknown(ctx context.Context, sinceMs int64) ([]Unknown, error) {
	query := `SELECT id,session_id,status FROM run WHERE status='interrupted_unknown' AND kind!='job'`
	var args []any
	if sinceMs > 0 {
		query += ` AND time_updated>=?`
		args = append(args, sinceMs)
	}
	query += ` ORDER BY time_created`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Unknown
	for rows.Next() {
		var u Unknown
		if err := rows.Scan(&u.RunID, &u.SessionID, &u.Status); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		trows, err := s.db.QueryContext(ctx, `SELECT tool FROM tool_intent WHERE run_id=? ORDER BY started_at`, out[i].RunID)
		if err != nil {
			return nil, err
		}
		for trows.Next() {
			var tool string
			if err := trows.Scan(&tool); err != nil {
				trows.Close()
				return nil, err
			}
			out[i].Tools = append(out[i].Tools, tool)
		}
		trows.Close()
	}
	return out, nil
}

type Run struct {
	ID          string
	SessionID   string
	ParentRunID string
	Status      string
	Kind        string
	Prompt      string
	Mode        string
	CWD         string
	AgentName   string
	Error       string
	Response    string
	Goal        string
	DoneCmd     string
	MaxTurns    int
	Turns       int
	StopReason  string
	TimeoutMS   int64
	CreatedAt   int64
	UpdatedAt   int64
	EndedAt     int64
}

func (s *Store) SetRunPlan(ctx context.Context, runID, goal, doneCmd string, maxTurns int) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE run SET goal=?,done_cmd=?,max_turns=?,time_updated=? WHERE id=?`,
		goal, doneCmd, maxTurns, time.Now().UnixMilli(), runID)
	return err
}

func (s *Store) SetRunPlanOwned(ctx context.Context, runID, leaseID, goal, doneCmd string, maxTurns int) error {
	res, err := s.db.ExecContext(ctx, `UPDATE run SET goal=?,done_cmd=?,max_turns=?,time_updated=?
		WHERE id=? AND status=? AND EXISTS (SELECT 1 FROM process_lease WHERE id=? AND run_id=?)`,
		goal, doneCmd, maxTurns, time.Now().UnixMilli(), runID, StatusRunning, leaseID, runID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return fmt.Errorf("run %s lease is not owned", runID)
	}
	return nil
}

func (s *Store) SetRunPromptOwned(ctx context.Context, runID, leaseID, prompt string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE run SET prompt=?,time_updated=?
		WHERE id=? AND status=? AND EXISTS (SELECT 1 FROM process_lease WHERE id=? AND run_id=?)`,
		prompt, time.Now().UnixMilli(), runID, StatusRunning, leaseID, runID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return fmt.Errorf("run %s lease is not owned", runID)
	}
	return nil
}

func (s *Store) SetRunProgress(ctx context.Context, runID string, turns int, stopReason string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE run SET turns=?,stop_reason=?,time_updated=? WHERE id=?`,
		turns, stopReason, time.Now().UnixMilli(), runID)
	return err
}

func (s *Store) SetRunProgressOwned(ctx context.Context, runID, leaseID string, turns int, stopReason string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE run SET turns=?,stop_reason=?,time_updated=?
		WHERE id=? AND status=? AND EXISTS (SELECT 1 FROM process_lease WHERE id=? AND run_id=?)`,
		turns, stopReason, time.Now().UnixMilli(), runID, StatusRunning, leaseID, runID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return fmt.Errorf("run %s lease is not owned", runID)
	}
	return nil
}

func (s *Store) ListRuns(ctx context.Context, limit int) ([]Run, error) {
	return s.listRuns(ctx, "session_id", "", limit)
}

func (s *Store) ListRunsBySession(ctx context.Context, sessionID string, limit int) ([]Run, error) {
	return s.listRuns(ctx, "session_id", sessionID, limit)
}

func (s *Store) ListRunsSince(ctx context.Context, sessionID string, sinceMS int64, limit int) ([]Run, error) {
	return s.listRunsSince(ctx, "session_id", sessionID, sinceMS, limit)
}

func (s *Store) ListChildRuns(ctx context.Context, parentRunID string, limit int) ([]Run, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+runColumns+` FROM run
		WHERE kind!='job' AND parent_run_id=? AND session_id=(SELECT session_id FROM run WHERE id=?)
		ORDER BY time_created DESC,id DESC LIMIT ?`, parentRunID, parentRunID, limit)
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

func (s *Store) ChildCounts(ctx context.Context, parentRunID string) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM run WHERE parent_run_id=? GROUP BY status`, parentRunID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return nil, err
		}
		out[status] = n
	}
	return out, rows.Err()
}

func (s *Store) listRuns(ctx context.Context, column, value string, limit int) ([]Run, error) {
	return s.listRunsSince(ctx, column, value, 0, limit)
}

func (s *Store) listRunsSince(ctx context.Context, column, value string, sinceMS int64, limit int) ([]Run, error) {
	if limit <= 0 {
		limit = 100
	}
	q := `SELECT ` + runColumns + ` FROM run WHERE kind!='job'`
	var args []any
	if value != "" {
		q += ` AND ` + column + `=?`
		args = append(args, value)
	}
	if sinceMS > 0 {
		q += ` AND time_created>=?`
		args = append(args, sinceMS)
	}
	q += ` ORDER BY time_created DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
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

type Intent struct {
	ID        string `json:"id"`
	RunID     string `json:"run_id"`
	SessionID string `json:"session_id"`
	Tool      string `json:"tool"`
	Outcome   string `json:"outcome"`
	StartedAt int64  `json:"started_at"`
	EndedAt   int64  `json:"ended_at"`
}

func (s *Store) ListIntents(ctx context.Context, sessionID string, limit int) ([]Intent, error) {
	return s.listIntents(ctx, "session_id", sessionID, limit)
}

func (s *Store) ListIntentsByRun(ctx context.Context, runID string, limit int) ([]Intent, error) {
	return s.listIntents(ctx, "run_id", runID, limit)
}

func (s *Store) ListIntentsSince(ctx context.Context, sessionID string, sinceMS int64, limit int) ([]Intent, error) {
	return s.listIntentsSince(ctx, "session_id", sessionID, sinceMS, limit)
}

func (s *Store) listIntents(ctx context.Context, column, value string, limit int) ([]Intent, error) {
	return s.listIntentsSince(ctx, column, value, 0, limit)
}

func (s *Store) listIntentsSince(ctx context.Context, column, value string, sinceMS int64, limit int) ([]Intent, error) {
	if limit <= 0 {
		limit = 100
	}
	q := `SELECT id,run_id,session_id,tool,COALESCE(outcome,''),started_at,COALESCE(ended_at,0) FROM tool_intent`
	args := []any{}
	if value != "" {
		q += ` WHERE ` + column + `=?`
		args = append(args, value)
	}
	if sinceMS > 0 {
		if value == "" {
			q += ` WHERE started_at>=?`
		} else {
			q += ` AND started_at>=?`
		}
		args = append(args, sinceMS)
	}
	q += ` ORDER BY started_at DESC, id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Intent
	for rows.Next() {
		var it Intent
		if err := rows.Scan(&it.ID, &it.RunID, &it.SessionID, &it.Tool, &it.Outcome, &it.StartedAt, &it.EndedAt); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

type Job struct {
	ID         string `json:"id"`
	SessionID  string `json:"session_id"`
	Prompt     string `json:"prompt"`
	Mode       string `json:"mode"`
	CWD        string `json:"cwd"`
	AgentName  string `json:"agent_name"`
	Effort     string `json:"effort"`
	Status     string `json:"status"`
	Error      string `json:"error"`
	CreatedAt  int64  `json:"created_at"`
	StartedAt  int64  `json:"started_at"`
	FinishedAt int64  `json:"finished_at"`
}

func (s *Store) EnqueueJob(ctx context.Context, sessionID, prompt, mode, cwd string) (string, error) {
	return s.EnqueueJobWithAgent(ctx, sessionID, prompt, mode, cwd, "", "")
}

func (s *Store) EnqueueJobWithAgent(ctx context.Context, sessionID, prompt, mode, cwd, agentName, effort string) (string, error) {
	id := newID("job")
	now := time.Now().UnixMilli()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO run(id,session_id,parent_run_id,status,kind,prompt,mode,cwd,agent_name,effort,time_created,time_updated) VALUES(?,?,'',?,?,?,?,?,?,?,?,?)`,
		id, sessionID, StatusPending, KindJob, prompt, mode, cwd, agentName, effort, now, now)
	if err != nil {
		return "", err
	}
	return id, nil
}

func (s *Store) ListJobs(ctx context.Context, status string) ([]Job, error) {
	query := `SELECT id,session_id,prompt,mode,cwd,COALESCE(agent_name,''),COALESCE(effort,''),status,error,time_created,time_updated,COALESCE(time_ended,0) FROM run WHERE kind='job'`
	var args []any
	if status != "" {
		query += ` AND status=?`
		args = append(args, jobToRunStatus(status))
	}
	query += ` ORDER BY time_created`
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
		if err := rows.Scan(&j.ID, &j.SessionID, &j.Prompt, &j.Mode, &j.CWD, &j.AgentName, &j.Effort, &runStatus, &j.Error, &j.CreatedAt, &updated, &ended); err != nil {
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

func (s *Store) ClaimJob(ctx context.Context) (*Job, error) { return s.claimJob(ctx, "") }

func (s *Store) ClaimJobByID(ctx context.Context, id string) (*Job, error) {
	return s.claimJob(ctx, id)
}

func (s *Store) claimJob(ctx context.Context, id string) (*Job, error) {
	now := time.Now().UnixMilli()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	query := `SELECT id,session_id,prompt,mode,cwd,COALESCE(agent_name,''),COALESCE(effort,'') FROM run WHERE kind='job' AND status=?`
	args := []any{StatusPending}
	if id != "" {
		query += ` AND id=?`
		args = append(args, id)
	}
	query += ` ORDER BY time_created LIMIT 1`
	var j Job
	if err := tx.QueryRowContext(ctx, query, args...).Scan(&j.ID, &j.SessionID, &j.Prompt, &j.Mode, &j.CWD, &j.AgentName, &j.Effort); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE run SET status=?, time_updated=? WHERE id=? AND kind=? AND status=?`,
		StatusRunning, now, j.ID, KindJob, StatusPending)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, nil
	}

	host, _ := os.Hostname()
	if _, err := tx.ExecContext(ctx, `DELETE FROM process_lease WHERE run_id=?`, j.ID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO process_lease(id,run_id,pid,host,expires_at) VALUES(?,?,?,?,?)`,
		newID("lease"), j.ID, os.Getpid(), host, now+defaultLeaseMs); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	j.Status = JobRunning
	j.StartedAt = now
	return &j, nil
}

func (s *Store) FinishJob(ctx context.Context, id, status, errMsg string) error {
	now := time.Now().UnixMilli()
	if _, err := s.db.ExecContext(ctx, `UPDATE run SET status=?, error=?, time_updated=?, time_ended=? WHERE id=? AND kind=?`,
		jobToRunStatus(status), errMsg, now, now, id, KindJob); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM process_lease WHERE run_id=?`, id)
	return err
}

func (s *Store) ExpireDeadLeases(ctx context.Context) (int, error) {
	host, err := os.Hostname()
	if err != nil {
		return 0, err
	}
	now := time.Now().UnixMilli()
	rows, err := s.db.QueryContext(ctx,
		`SELECT DISTINCT pid FROM process_lease WHERE host=? AND expires_at >= ?`, host, now)
	if err != nil {
		return 0, err
	}
	var pids []int
	for rows.Next() {
		var pid int
		if err := rows.Scan(&pid); err != nil {
			rows.Close()
			return 0, err
		}
		pids = append(pids, pid)
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	self := os.Getpid()
	total := 0
	for _, pid := range pids {
		if pid == self || pidAlive(pid) {
			continue
		}
		res, err := s.db.ExecContext(ctx,
			`UPDATE process_lease SET expires_at=0 WHERE host=? AND pid=?`, host, pid)
		if err != nil {
			return total, err
		}
		n, _ := res.RowsAffected()
		total += int(n)
	}
	return total, nil
}

func (s *Store) FailStaleRunningJobs(ctx context.Context) (int, error) {
	return s.failStaleRunningJobsAt(ctx, time.Now().UnixMilli())
}

func (s *Store) failStaleRunningJobsAt(ctx context.Context, now int64) (int, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE run SET status=?, error=?, time_updated=?, time_ended=? WHERE kind=? AND status=?
		AND id NOT IN (SELECT run_id FROM process_lease WHERE expires_at >= ?)`,
		StatusFailed, "interrupted", now, now, KindJob, StatusRunning, now)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

type LiveRegistry struct {
	mu       sync.Mutex
	cancels  map[string]context.CancelFunc
	runs     map[string]string
	sessions map[string]string
}

func NewLiveRegistry() *LiveRegistry {
	return &LiveRegistry{
		cancels:  map[string]context.CancelFunc{},
		runs:     map[string]string{},
		sessions: map[string]string{},
	}
}

var defaultLive = NewLiveRegistry()

func Live() *LiveRegistry { return defaultLive }

func (r *LiveRegistry) Add(runID, sessionID string, cancel context.CancelFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cancels[runID] = cancel
	r.runs[runID] = sessionID
	if sessionID != "" {
		r.sessions[sessionID] = runID
	}
}

func (r *LiveRegistry) Cancel(runID string) bool {
	r.mu.Lock()
	cancel, ok := r.cancels[runID]
	r.mu.Unlock()
	if ok && cancel != nil {
		cancel()
	}
	return ok
}

func (r *LiveRegistry) CancelBySession(sessionID string) bool {
	r.mu.Lock()
	runID, ok := r.sessions[sessionID]
	r.mu.Unlock()
	if !ok {
		return false
	}
	return r.Cancel(runID)
}

func (r *LiveRegistry) Remove(runID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if sessionID, ok := r.runs[runID]; ok {
		delete(r.sessions, sessionID)
		delete(r.runs, runID)
	}
	delete(r.cancels, runID)
}

func (r *LiveRegistry) Active() map[string]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]string, len(r.runs))
	for id, sid := range r.runs {
		out[id] = sid
	}
	return out
}

type LiveStore struct {
	*Store
	Reg    *LiveRegistry
	Cancel context.CancelFunc

	OnBegin func(runID, sessionID string)

	OnBeginOwned func(runID, leaseID, sessionID string)
}

func (l *LiveStore) Begin(ctx context.Context, sessionID string) (string, string, error) {
	runID, leaseID, err := l.Store.Begin(ctx, sessionID)
	if err == nil {
		if l.Reg != nil {
			l.Reg.Add(runID, sessionID, l.Cancel)
		}
		if l.OnBegin != nil {
			l.OnBegin(runID, sessionID)
		}
		if l.OnBeginOwned != nil {
			l.OnBeginOwned(runID, leaseID, sessionID)
		}
	}
	return runID, leaseID, err
}

func (l *LiveStore) BeginChild(ctx context.Context, sessionID, parentRunID string) (string, string, error) {
	runID, leaseID, err := l.Store.BeginChild(ctx, sessionID, parentRunID)
	if err == nil {
		if l.Reg != nil {
			l.Reg.Add(runID, sessionID, l.Cancel)
		}
		if l.OnBegin != nil {
			l.OnBegin(runID, sessionID)
		}
		if l.OnBeginOwned != nil {
			l.OnBeginOwned(runID, leaseID, sessionID)
		}
	}
	return runID, leaseID, err
}

func (l *LiveStore) Adopt(ctx context.Context, runID string) (string, error) {
	leaseID, err := l.Store.Adopt(ctx, runID)
	if err == nil {
		if l.Reg != nil {
			sessionID := ""
			if adopted, getErr := l.Store.GetRun(ctx, runID); getErr == nil && adopted != nil {
				sessionID = adopted.SessionID
			}
			l.Reg.Add(runID, sessionID, l.Cancel)
		}
		if l.OnBegin != nil {
			l.OnBegin(runID, "")
		}
		if l.OnBeginOwned != nil {
			l.OnBeginOwned(runID, leaseID, "")
		}
	}
	return leaseID, err
}

func (l *LiveStore) Finish(ctx context.Context, runID, status string) error {
	if l.Reg != nil {
		l.Reg.Remove(runID)
	}
	return l.Store.Finish(ctx, runID, status)
}

func (l *LiveStore) FinishOwned(ctx context.Context, runID, leaseID, status string) error {
	err := l.Store.FinishOwned(ctx, runID, leaseID, status)
	if err == nil && l.Reg != nil {
		l.Reg.Remove(runID)
	}
	return err
}

func (l *LiveStore) MarkUnknownOwned(ctx context.Context, runID, leaseID string) error {
	err := l.Store.MarkUnknownOwned(ctx, runID, leaseID)
	if err == nil && l.Reg != nil {
		l.Reg.Remove(runID)
	}
	return err
}
