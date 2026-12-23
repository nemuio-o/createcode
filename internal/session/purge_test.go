package session

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/checkpoint"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/schedule"
)

func countQuery(t *testing.T, st *Store, query string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := st.DB().QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("count query %q: %v", query, err)
	}
	return n
}

func seedSessionRows(t *testing.T, st *Store, id string) {
	t.Helper()
	ctx := context.Background()
	runID := "run_" + id
	if err := st.AppendMessages(ctx, id, []provider.Message{{Role: provider.RoleUser, Content: "message-marker-" + id}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO approvals(id,run_id,session,tool,args,status,requested_at,expires_at) VALUES(?,?,?,?,?,?,?,?)`,
		"apr_"+id, runID, id, "bash", "{}", "pending", 1, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO errors(session,run_id,message,created_at) VALUES(?,?,?,?)`,
		id, runID, "error", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO questions(id,session_id,run_id,questions,status,created_at,expires_at) VALUES(?,?,?,?,?,?,?)`,
		"que_"+id, id, runID, "[]", "pending", 1, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO notifications(session,type,payload,created_at) VALUES(?,?,?,?)`,
		id, "approval", "{}", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendEvent(ctx, id, "log", `{"output":"log-marker"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO events(session,type,payload,ts) VALUES(?,'audit',?,?)`,
		id, `{"detail":"audit-marker"}`, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO usage_daily(day,session_id,model,input_tokens,output_tokens,unknown) VALUES(?,?,?,?,?,?)`,
		"2026-12-01", id, "m", 10, 2, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO run(id,session_id,status,time_created,time_updated) VALUES(?,?,?,?,?)`,
		runID, id, "completed", 1, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO tool_intent(id,run_id,session_id,tool,started_at,outcome,ended_at) VALUES(?,?,?,?,?,?,?)`,
		"int_"+id, runID, id, "bash", 1, "ok", 2); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO process_lease(id,run_id,pid,host,expires_at) VALUES(?,?,?,?,?)`,
		"lea_"+id, runID, 1, "host", 2); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO run_stop(run_id,requested_at) VALUES(?,?)`, runID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO run_resume(source_run_id,resumed_run_id,created_at) VALUES(?,?,?)`,
		runID, "resumed_"+runID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO run_retry(source_run_id,retried_run_id,created_at) VALUES(?,?,?)`,
		runID, "retried_"+runID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO checkpoints(session_id,path,existed,content,created_at,run_id,operation) VALUES(?,?,?,?,?,?,?)`,
		id, "file.txt", 1, []byte("checkpoint-content"), 1, runID, "write"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO schedules(id,session_id,cwd,prompt,mode,run_at,status,created_at) VALUES(?,?,?,?,?,?,?,?)`,
		"sch_"+id, id, "/x", "later", "plan", 10, "pending", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO temporary_session_operations(operation_hash,request_hash,session_id,owner_subject) VALUES(?,?,?,?)`,
		"op_"+id, "req_"+id, id, "owner"); err != nil {
		t.Fatal(err)
	}
}

func assertSessionPurged(t *testing.T, st *Store, id, other string) {
	t.Helper()
	runID := "run_" + id
	checks := []struct {
		name  string
		query string
		arg   string
	}{
		{"sessions", `SELECT COUNT(*) FROM sessions WHERE id=?`, id},
		{"messages", `SELECT COUNT(*) FROM messages WHERE session_id=?`, id},
		{"approvals", `SELECT COUNT(*) FROM approvals WHERE session=?`, id},
		{"errors", `SELECT COUNT(*) FROM errors WHERE session=?`, id},
		{"questions", `SELECT COUNT(*) FROM questions WHERE session_id=?`, id},
		{"notifications", `SELECT COUNT(*) FROM notifications WHERE session=?`, id},
		{"events", `SELECT COUNT(*) FROM events WHERE session=? AND type<>'audit'`, id},
		{"usage_daily", `SELECT COUNT(*) FROM usage_daily WHERE session_id=?`, id},
		{"run", `SELECT COUNT(*) FROM run WHERE session_id=?`, id},
		{"tool_intent", `SELECT COUNT(*) FROM tool_intent WHERE session_id=?`, id},
		{"process_lease", `SELECT COUNT(*) FROM process_lease WHERE run_id=?`, runID},
		{"run_stop", `SELECT COUNT(*) FROM run_stop WHERE run_id=?`, runID},
		{"run_resume", `SELECT COUNT(*) FROM run_resume WHERE source_run_id=?`, runID},
		{"run_retry", `SELECT COUNT(*) FROM run_retry WHERE source_run_id=?`, runID},
		{"checkpoints", `SELECT COUNT(*) FROM checkpoints WHERE session_id=?`, id},
		{"schedules", `SELECT COUNT(*) FROM schedules WHERE session_id=?`, id},
		{"temporary_session_operations", `SELECT COUNT(*) FROM temporary_session_operations WHERE session_id=?`, id},
		{"trashed_sessions", `SELECT COUNT(*) FROM trashed_sessions WHERE session_id=?`, id},
		{"search_documents", `SELECT COUNT(*) FROM search_documents WHERE session_id=?`, id},
	}
	for _, check := range checks {
		if n := countQuery(t, st, check.query, check.arg); n != 0 {
			t.Errorf("purged session %s: %s = %d, want 0", id, check.name, n)
		}
	}
	if n := countQuery(t, st, `SELECT COUNT(*) FROM run_resume WHERE source_run_id=?`, runID); n != 0 {
		t.Errorf("run_resume rows = %d", n)
	}
	if n := countQuery(t, st, `SELECT COUNT(*) FROM events WHERE session=? AND type='audit'`, id); n != 1 {
		t.Errorf("audit events for %s = %d, want 1", id, n)
	}

	otherRun := "run_" + other
	otherChecks := []struct {
		name  string
		query string
		arg   string
	}{
		{"sessions", `SELECT COUNT(*) FROM sessions WHERE id=?`, other},
		{"messages", `SELECT COUNT(*) FROM messages WHERE session_id=?`, other},
		{"approvals", `SELECT COUNT(*) FROM approvals WHERE session=?`, other},
		{"errors", `SELECT COUNT(*) FROM errors WHERE session=?`, other},
		{"questions", `SELECT COUNT(*) FROM questions WHERE session_id=?`, other},
		{"notifications", `SELECT COUNT(*) FROM notifications WHERE session=?`, other},
		{"events", `SELECT COUNT(*) FROM events WHERE session=? AND type<>'audit'`, other},
		{"usage_daily", `SELECT COUNT(*) FROM usage_daily WHERE session_id=?`, other},
		{"run", `SELECT COUNT(*) FROM run WHERE session_id=?`, other},
		{"tool_intent", `SELECT COUNT(*) FROM tool_intent WHERE session_id=?`, other},
		{"process_lease", `SELECT COUNT(*) FROM process_lease WHERE run_id=?`, otherRun},
		{"run_stop", `SELECT COUNT(*) FROM run_stop WHERE run_id=?`, otherRun},
		{"run_resume", `SELECT COUNT(*) FROM run_resume WHERE source_run_id=?`, otherRun},
		{"run_retry", `SELECT COUNT(*) FROM run_retry WHERE source_run_id=?`, otherRun},
		{"checkpoints", `SELECT COUNT(*) FROM checkpoints WHERE session_id=?`, other},
		{"schedules", `SELECT COUNT(*) FROM schedules WHERE session_id=?`, other},
		{"temporary_session_operations", `SELECT COUNT(*) FROM temporary_session_operations WHERE session_id=?`, other},
	}
	for _, check := range otherChecks {
		if n := countQuery(t, st, check.query, check.arg); n != 1 {
			t.Errorf("untouched session %s: %s = %d, want 1", other, check.name, n)
		}
	}
	if n := countQuery(t, st, `SELECT COUNT(*) FROM events WHERE session=? AND type='audit'`, other); n != 1 {
		t.Errorf("audit events for untouched %s = %d, want 1", other, n)
	}
	if n := countQuery(t, st, `SELECT COUNT(*) FROM usage_daily WHERE day='2026-12-01' AND model='m' AND session_id='deleted-temporary:owner' AND input_tokens=10 AND output_tokens=2 AND unknown=1`); n != 1 {
		t.Errorf("detached usage row = %d, want 1", n)
	}
	var input, output int64
	if err := st.DB().QueryRow(`SELECT COALESCE(SUM(input_tokens),0), COALESCE(SUM(output_tokens),0) FROM usage_daily WHERE day='2026-12-01' AND model='m'`).Scan(&input, &output); err != nil {
		t.Fatal(err)
	}
	if input != 20 || output != 4 {
		t.Errorf("usage totals = %d/%d, want 20/4", input, output)
	}
	rows, err := st.DailyUsage(context.Background(), "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range rows {
		if row.Day == "2026-12-01" && row.Model == "m" {
			found = true
			if row.InputTokens != 20 || row.OutputTokens != 4 || row.Unknown != 2 {
				t.Errorf("DailyUsage row = %+v, want 20/4/2", row)
			}
		}
	}
	if !found {
		t.Fatalf("DailyUsage missing detached aggregate: %+v", rows)
	}
}

func newPurgeStore(t *testing.T) (*Store, string, string) {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "purge.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := run.New(st.DB()); err != nil {
		t.Fatal(err)
	}
	if _, err := checkpoint.New(st.DB()); err != nil {
		t.Fatal(err)
	}
	if _, err := schedule.New(st.DB()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	a, err := st.CreateSession(ctx, "drop", "/a", "m")
	if err != nil {
		t.Fatal(err)
	}
	b, err := st.CreateSession(ctx, "keep", "/b", "m")
	if err != nil {
		t.Fatal(err)
	}
	seedSessionRows(t, st, a)
	seedSessionRows(t, st, b)
	return st, a, b
}

func TestPurgeSessionsRemovesRelatedData(t *testing.T) {
	ctx := context.Background()
	t.Run("DeleteSession", func(t *testing.T) {
		st, a, b := newPurgeStore(t)
		if _, err := st.DB().Exec(`INSERT INTO trashed_sessions(session_id,trashed_at) VALUES(?,?)`, a, 1); err != nil {
			t.Fatal(err)
		}
		n, err := st.DeleteSession(ctx, a)
		if err != nil || n != 1 {
			t.Fatalf("DeleteSession = %d, %v", n, err)
		}
		assertSessionPurged(t, st, a, b)
	})
	t.Run("PurgeTrashed", func(t *testing.T) {
		st, a, b := newPurgeStore(t)
		if err := st.SetTrashed(ctx, a); err != nil {
			t.Fatal(err)
		}
		n, err := st.PurgeTrashed(ctx)
		if err != nil || n != 1 {
			t.Fatalf("PurgeTrashed = %d, %v", n, err)
		}
		assertSessionPurged(t, st, a, b)
	})
	t.Run("PurgeSessionsBefore", func(t *testing.T) {
		st, a, b := newPurgeStore(t)
		old := time.Now().Add(-2 * time.Hour).UnixMilli()
		if _, err := st.DB().Exec(`UPDATE sessions SET updated_at=? WHERE id=?`, old, a); err != nil {
			t.Fatal(err)
		}
		if _, err := st.DB().Exec(`INSERT INTO trashed_sessions(session_id,trashed_at) VALUES(?,?)`, a, 1); err != nil {
			t.Fatal(err)
		}
		n, err := st.PurgeSessionsBefore(ctx, time.Now().Add(-time.Hour).UnixMilli())
		if err != nil || n != 1 {
			t.Fatalf("PurgeSessionsBefore = %d, %v", n, err)
		}
		assertSessionPurged(t, st, a, b)
	})
}

func TestPurgeRollsBackOnError(t *testing.T) {
	st, a, _ := newPurgeStore(t)
	if _, err := st.DB().Exec(`CREATE TRIGGER purge_abort BEFORE DELETE ON sessions BEGIN SELECT RAISE(ABORT, 'purge aborted'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeleteSession(context.Background(), a); err == nil {
		t.Fatal("DeleteSession succeeded despite abort trigger")
	}
	if n := countQuery(t, st, `SELECT COUNT(*) FROM sessions WHERE id=?`, a); n != 1 {
		t.Fatalf("session rows = %d, want 1", n)
	}
	if n := countQuery(t, st, `SELECT COUNT(*) FROM messages WHERE session_id=?`, a); n != 1 {
		t.Fatalf("messages = %d, want 1", n)
	}
	if n := countQuery(t, st, `SELECT COUNT(*) FROM run WHERE session_id=?`, a); n != 1 {
		t.Fatalf("run rows = %d, want 1", n)
	}
	if n := countQuery(t, st, `SELECT COUNT(*) FROM checkpoints WHERE session_id=?`, a); n != 1 {
		t.Fatalf("checkpoints = %d, want 1", n)
	}
	if n := countQuery(t, st, `SELECT COUNT(*) FROM usage_daily WHERE session_id=?`, a); n != 1 {
		t.Fatalf("usage_daily = %d, want 1", n)
	}
	if n := countQuery(t, st, `SELECT COUNT(*) FROM temporary_session_operations WHERE session_id=?`, a); n != 1 {
		t.Fatalf("temporary operations = %d, want 1", n)
	}
}

func TestPurgeWithoutAuxiliaryTables(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "plain", "/a", "m")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendEvent(ctx, id, "log", `{"output":"plain-log"}`); err != nil {
		t.Fatal(err)
	}
	n, err := st.DeleteSession(ctx, id)
	if err != nil || n != 1 {
		t.Fatalf("DeleteSession = %d, %v", n, err)
	}
	if got := countQuery(t, st, `SELECT COUNT(*) FROM events WHERE session=?`, id); got != 0 {
		t.Fatalf("events = %d, want 0", got)
	}
}

func TestForkLineageSurvivesParentPurge(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	parent, err := st.CreateSession(ctx, "parent", "/a", "m")
	if err != nil {
		t.Fatal(err)
	}
	child, err := st.CreateSession(ctx, "child", "/a", "m")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO session_forks(child_id,parent_id,seq,created_at) VALUES(?,?,?,?)`, child, parent, 0, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeleteSession(ctx, parent); err != nil {
		t.Fatal(err)
	}
	lineage, children, err := st.ForkLineage(ctx, child)
	if err != nil {
		t.Fatalf("ForkLineage after parent purge: %v", err)
	}
	if lineage == nil || lineage.SessionID != parent || lineage.Title != "" {
		t.Fatalf("parent lineage = %+v, want missing-title link to %s", lineage, parent)
	}
	if len(children) != 0 {
		t.Fatalf("children = %+v, want none", children)
	}
	if _, _, err := st.ForkLineage(ctx, parent); err != nil {
		t.Fatalf("ForkLineage for purged parent: %v", err)
	}
}

func TestHasActiveRun(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	if _, err := run.New(st.DB()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "active", "/a", "m")
	if err != nil {
		t.Fatal(err)
	}
	if active, err := st.HasActiveRun(ctx, id); err != nil || active {
		t.Fatalf("HasActiveRun initial = %v, %v", active, err)
	}
	if _, err := st.DB().Exec(`INSERT INTO run(id,session_id,status,time_created,time_updated) VALUES(?,?,?,?,?)`, "run_"+id, id, "pending", 1, 1); err != nil {
		t.Fatal(err)
	}
	if active, err := st.HasActiveRun(ctx, id); err != nil || !active {
		t.Fatalf("HasActiveRun pending = %v, %v", active, err)
	}
	if _, err := st.DB().Exec(`UPDATE run SET status='completed' WHERE id=?`, "run_"+id); err != nil {
		t.Fatal(err)
	}
	if active, err := st.HasActiveRun(ctx, id); err != nil || active {
		t.Fatalf("HasActiveRun completed = %v, %v", active, err)
	}
}

func TestSweepOrphanedData(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "orphan.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := run.New(st.DB()); err != nil {
		t.Fatal(err)
	}
	if _, err := checkpoint.New(st.DB()); err != nil {
		t.Fatal(err)
	}
	if _, err := schedule.New(st.DB()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	live, err := st.CreateSession(ctx, "live", "/a", "m")
	if err != nil {
		t.Fatal(err)
	}
	seedSessionRows(t, st, live)
	orphan := "ses_0000000000000000"
	if _, err := st.DB().Exec(`DELETE FROM trashed_sessions WHERE session_id=?`, orphan); err != nil {
		t.Fatal(err)
	}
	runID := "run_" + orphan
	inserts := []struct {
		query string
		args  []any
	}{
		{`INSERT INTO approvals(id,run_id,session,tool,args,status,requested_at,expires_at) VALUES(?,?,?,?,?,?,?,?)`, []any{"apr_" + orphan, runID, orphan, "bash", "{}", "pending", 1, 0}},
		{`INSERT INTO errors(session,run_id,message,created_at) VALUES(?,?,?,?)`, []any{orphan, runID, "error", 1}},
		{`INSERT INTO questions(id,session_id,run_id,questions,status,created_at,expires_at) VALUES(?,?,?,?,?,?,?)`, []any{"que_" + orphan, orphan, runID, "[]", "pending", 1, 2}},
		{`INSERT INTO notifications(session,type,payload,created_at) VALUES(?,?,?,?)`, []any{orphan, "approval", "{}", 1}},
		{`INSERT INTO events(session,type,payload,ts) VALUES(?,'log',?,?)`, []any{orphan, `{"output":"orphan-log"}`, 1}},
		{`INSERT INTO events(session,type,payload,ts) VALUES(?,'audit',?,?)`, []any{orphan, `{"detail":"orphan-audit"}`, 1}},
		{`INSERT INTO usage_daily(day,session_id,model,input_tokens,output_tokens,unknown) VALUES(?,?,?,?,?,?)`, []any{"2026-12-02", orphan, "m", 7, 3, 1}},
		{`INSERT INTO run(id,session_id,status,time_created,time_updated) VALUES(?,?,?,?,?)`, []any{runID, orphan, "completed", 1, 1}},
		{`INSERT INTO tool_intent(id,run_id,session_id,tool,started_at,outcome,ended_at) VALUES(?,?,?,?,?,?,?)`, []any{"int_" + orphan, runID, orphan, "bash", 1, "ok", 2}},
		{`INSERT INTO process_lease(id,run_id,pid,host,expires_at) VALUES(?,?,?,?,?)`, []any{"lea_" + orphan, runID, 1, "host", 2}},
		{`INSERT INTO run_stop(run_id,requested_at) VALUES(?,?)`, []any{runID, 1}},
		{`INSERT INTO run_resume(source_run_id,resumed_run_id,created_at) VALUES(?,?,?)`, []any{runID, "resumed_" + runID, 1}},
		{`INSERT INTO run_retry(source_run_id,retried_run_id,created_at) VALUES(?,?,?)`, []any{runID, "retried_" + runID, 1}},
		{`INSERT INTO checkpoints(session_id,path,existed,content,created_at,run_id,operation) VALUES(?,?,?,?,?,?,?)`, []any{orphan, "file.txt", 1, []byte("orphan-checkpoint"), 1, runID, "write"}},
		{`INSERT INTO schedules(id,session_id,cwd,prompt,mode,run_at,status,created_at) VALUES(?,?,?,?,?,?,?,?)`, []any{"sch_" + orphan, orphan, "/x", "later", "plan", 10, "pending", 1}},
		{`INSERT INTO temporary_session_operations(operation_hash,request_hash,session_id,owner_subject) VALUES(?,?,?,?)`, []any{"op_" + orphan, "req_" + orphan, orphan, "owner"}},
		{`INSERT INTO trashed_sessions(session_id,trashed_at) VALUES(?,?)`, []any{orphan, 1}},
	}
	for _, insert := range inserts {
		if _, err := st.DB().Exec(insert.query, insert.args...); err != nil {
			t.Fatalf("seed orphan: %v", err)
		}
	}

	dry, err := st.SweepOrphanedData(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if dry.Total() == 0 {
		t.Fatal("dry-run found no orphan rows")
	}
	if n := countQuery(t, st, `SELECT COUNT(*) FROM approvals WHERE session=?`, orphan); n != 1 {
		t.Fatalf("dry-run deleted approvals: %d", n)
	}
	if n := countQuery(t, st, `SELECT COUNT(*) FROM usage_daily WHERE session_id=?`, orphan); n != 1 {
		t.Fatalf("dry-run moved usage: %d", n)
	}

	got, err := st.SweepOrphanedData(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if got.Total() != dry.Total() {
		t.Fatalf("sweep total = %d, dry total = %d", got.Total(), dry.Total())
	}
	for _, check := range []struct {
		name  string
		query string
		arg   string
	}{
		{"events", `SELECT COUNT(*) FROM events WHERE session=? AND type<>'audit'`, orphan},
		{"approvals", `SELECT COUNT(*) FROM approvals WHERE session=?`, orphan},
		{"errors", `SELECT COUNT(*) FROM errors WHERE session=?`, orphan},
		{"questions", `SELECT COUNT(*) FROM questions WHERE session_id=?`, orphan},
		{"notifications", `SELECT COUNT(*) FROM notifications WHERE session=?`, orphan},
		{"usage_daily", `SELECT COUNT(*) FROM usage_daily WHERE session_id=?`, orphan},
		{"run", `SELECT COUNT(*) FROM run WHERE session_id=?`, orphan},
		{"tool_intent", `SELECT COUNT(*) FROM tool_intent WHERE session_id=?`, orphan},
		{"process_lease", `SELECT COUNT(*) FROM process_lease WHERE run_id=?`, runID},
		{"run_stop", `SELECT COUNT(*) FROM run_stop WHERE run_id=?`, runID},
		{"checkpoints", `SELECT COUNT(*) FROM checkpoints WHERE session_id=?`, orphan},
		{"schedules", `SELECT COUNT(*) FROM schedules WHERE session_id=?`, orphan},
		{"temporary_session_operations", `SELECT COUNT(*) FROM temporary_session_operations WHERE session_id=?`, orphan},
		{"trashed_sessions", `SELECT COUNT(*) FROM trashed_sessions WHERE session_id=?`, orphan},
	} {
		if n := countQuery(t, st, check.query, check.arg); n != 0 {
			t.Errorf("after sweep %s = %d, want 0", check.name, n)
		}
	}
	if n := countQuery(t, st, `SELECT COUNT(*) FROM events WHERE session=? AND type='audit'`, orphan); n != 1 {
		t.Errorf("audit events should be kept, got %d", n)
	}
	if n := countQuery(t, st, `SELECT COUNT(*) FROM usage_daily WHERE day='2026-12-02' AND session_id='deleted-temporary:owner' AND model='m' AND input_tokens=7 AND output_tokens=3 AND unknown=1`); n != 1 {
		t.Errorf("orphan usage aggregate = %d, want 1", n)
	}
	if n := countQuery(t, st, `SELECT COUNT(*) FROM sessions WHERE id=?`, live); n != 1 {
		t.Errorf("live session removed")
	}
	if n := countQuery(t, st, `SELECT COUNT(*) FROM run WHERE session_id=?`, live); n != 1 {
		t.Errorf("live run removed")
	}
	if n := countQuery(t, st, `SELECT COUNT(*) FROM usage_daily WHERE session_id=?`, live); n != 1 {
		t.Errorf("live usage removed")
	}
	if n := countQuery(t, st, `SELECT COUNT(*) FROM checkpoints WHERE session_id=?`, live); n != 1 {
		t.Errorf("live checkpoints removed")
	}
	if n := countQuery(t, st, `SELECT COUNT(*) FROM schedules WHERE session_id=?`, live); n != 1 {
		t.Errorf("live schedules removed")
	}
}

// More rows than SQLite takes as bound values in one statement (32,766).
func TestCleanUpManyRuns(t *testing.T) {
	const many = 40000
	st, err := Open(filepath.Join(t.TempDir(), "many.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := run.New(st.DB()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	trashed, err := st.CreateSession(ctx, "trashed", "/a", "m")
	if err != nil {
		t.Fatal(err)
	}
	live, err := st.CreateSession(ctx, "live", "/a", "m")
	if err != nil {
		t.Fatal(err)
	}
	seed := func(prefix, session string, count int) {
		t.Helper()
		numbers := `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<?) `
		for _, insert := range []struct {
			query string
			args  []any
		}{
			{`INSERT INTO run(id,session_id,status,time_created,time_updated) SELECT ?||i,?,'completed',1,1 FROM n`, []any{prefix, session}},
			{`INSERT INTO run_stop(run_id,requested_at) SELECT ?||i,1 FROM n`, []any{prefix}},
			{`INSERT INTO run_retry(source_run_id,retried_run_id,created_at) SELECT ?||i,?||i,1 FROM n`, []any{prefix, prefix}},
		} {
			if _, err := st.DB().Exec(numbers+insert.query, append([]any{count}, insert.args...)...); err != nil {
				t.Fatal(err)
			}
		}
	}
	seed("run_gone_", "ses_gone", many)
	seed("run_trash_", trashed, many)
	seed("run_live_", live, 1)
	if _, err := st.DB().Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<?) INSERT INTO usage_daily(day,session_id,model,input_tokens,output_tokens,unknown) SELECT '2026-12-02','ses_old_'||i,'m',2,1,0 FROM n`, many); err != nil {
		t.Fatal(err)
	}

	got, err := st.SweepOrphanedData(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if got.Runs != many || got.RunStops != many || got.RunRetries != many || got.UsageDaily != many {
		t.Fatalf("sweep = %+v", got)
	}
	if n := countQuery(t, st, `SELECT SUM(input_tokens) FROM usage_daily WHERE session_id=?`, ""); n != 2*many {
		t.Fatalf("kept usage = %d", n)
	}
	tx, err := st.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if n, err := purgeSessionsTx(ctx, tx, []string{trashed}); err != nil || n != 1 {
		t.Fatalf("purge = %d, %v", n, err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"run", "run_stop", "run_retry"} {
		var n int
		if err := st.DB().QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Fatalf("%s: %d rows left, want only the live thread's", table, n)
		}
	}
}
