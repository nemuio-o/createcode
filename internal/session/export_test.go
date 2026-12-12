package session

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
)

func TestExportImportRoundTrip(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()

	id, err := st.CreateSession(ctx, "t", "/x", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(ctx, id, []provider.Message{
		{Role: provider.RoleUser, Content: "hi"},
		{Role: provider.RoleAssistant, Content: "yo"},
	}); err != nil {
		t.Fatal(err)
	}
	exp, err := st.Export(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	newID, err := st.Import(ctx, exp)
	if err != nil {
		t.Fatal(err)
	}
	if newID == id {
		t.Fatal("import should create a new session id")
	}
	got, err := st.History(ctx, newID)
	if err != nil || len(got) != 2 || got[1].Content != "yo" {
		t.Fatalf("imported history = %+v (err %v)", got, err)
	}
}

func TestExportImportPreservesTrashedState(t *testing.T) {
	src := openTemp(t)
	defer src.Close()
	ctx := context.Background()

	id, err := src.CreateSession(ctx, "trashed", "/x", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := src.SetTrashed(ctx, id); err != nil {
		t.Fatal(err)
	}
	var trashedAt int64
	if err := src.DB().QueryRowContext(ctx, `SELECT trashed_at FROM trashed_sessions WHERE session_id=?`, id).Scan(&trashedAt); err != nil {
		t.Fatal(err)
	}

	exp, err := src.Export(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(exp)
	if err != nil {
		t.Fatal(err)
	}
	var importedExport Export
	if err := json.Unmarshal(data, &importedExport); err != nil {
		t.Fatal(err)
	}
	dst := openTemp(t)
	defer dst.Close()
	newID, err := dst.Import(ctx, &importedExport)
	if err != nil {
		t.Fatal(err)
	}
	var importedTrashedAt int64
	if err := dst.DB().QueryRowContext(ctx, `SELECT trashed_at FROM trashed_sessions WHERE session_id=?`, newID).Scan(&importedTrashedAt); err != nil {
		t.Fatalf("imported session was not in trash: %v", err)
	}
	if importedTrashedAt != trashedAt {
		t.Fatalf("trashed_at = %d, want %d", importedTrashedAt, trashedAt)
	}
}

func TestExportImportPreservesMessageTimesCommentsAndAssociation(t *testing.T) {
	src := openTemp(t)
	defer src.Close()
	ctx := context.Background()
	id, err := src.CreateSession(ctx, "related data", "/workspace", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := src.AppendMessages(ctx, id, []provider.Message{{Role: provider.RoleUser, Content: "hello"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := src.AddDiffComment(ctx, DiffComment{SessionID: id, File: "main.go", Line: 7, Side: "new", Author: "user", Body: "keep this", OldLine: 6, NewLine: 7, Code: "line", Revision: "rev"}); err != nil {
		t.Fatal(err)
	}
	if _, err := src.DB().ExecContext(ctx, `UPDATE messages SET created_at=CASE seq WHEN 0 THEN 111 WHEN 1 THEN 222 END WHERE session_id=?`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := src.DB().ExecContext(ctx, `UPDATE diff_comments SET resolved=1,anchor_state='reanchored',response_run_id='run-old',response_state='completed',version=4 WHERE session_id=?`, id); err != nil {
		t.Fatal(err)
	}
	if err := src.SetProjectAssociation(ctx, id, "/associated-project"); err != nil {
		t.Fatal(err)
	}

	exp, err := src.Export(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(exp)
	if err != nil {
		t.Fatal(err)
	}
	var importedExport Export
	if err := json.Unmarshal(data, &importedExport); err != nil {
		t.Fatal(err)
	}
	dst := openTemp(t)
	defer dst.Close()
	newID, err := dst.Import(ctx, &importedExport)
	if err != nil {
		t.Fatal(err)
	}
	var times []int64
	rows, err := dst.DB().QueryContext(ctx, `SELECT created_at FROM messages WHERE session_id=? ORDER BY seq`, newID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var createdAt int64
		if err := rows.Scan(&createdAt); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		times = append(times, createdAt)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	if len(times) != 2 || times[0] != 111 || times[1] != 222 {
		t.Fatalf("message timestamps = %v, want [111 222]", times)
	}
	comments, err := dst.ListDiffComments(ctx, newID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(comments) != 1 || comments[0].Body != "keep this" || comments[0].Revision != "rev" || !comments[0].Resolved || comments[0].AnchorState != "reanchored" || comments[0].ResponseRunID != "run-old" || comments[0].ResponseState != "completed" || comments[0].Version != 4 {
		t.Fatalf("imported diff comments = %+v", comments)
	}
	if comments[0].SessionID != newID || comments[0].ID == 0 {
		t.Fatalf("imported diff comment identity = %+v", comments[0])
	}
	association, found, err := dst.GetProjectAssociation(ctx, newID)
	if err != nil || !found || association != "/associated-project" {
		t.Fatalf("project association = %q, %t, %v", association, found, err)
	}
}

func TestImportRejectsMismatchedMessageTimestamps(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	_, err := st.Import(context.Background(), &Export{
		Session:          Session{Title: "invalid timestamps", Model: "m"},
		Messages:         []provider.Message{{Role: provider.RoleUser, Content: "one"}},
		MessageCreatedAt: []int64{1, 2},
	})
	if err == nil {
		t.Fatal("expected timestamp length mismatch to fail")
	}
	sessions, messages, err := st.Counts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if sessions != 0 || messages != 0 {
		t.Fatalf("invalid import left %d sessions and %d messages", sessions, messages)
	}
}

func TestExportRevisionTracksEveryExportedTableMutation(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	sessionID, err := st.CreateSession(ctx, "revision", "/workspace", "m")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO messages(session_id,seq,role,created_at) VALUES(?,0,'user',1)`, sessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO trashed_sessions(session_id,trashed_at) VALUES(?,1)`, sessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO diff_comments(session_id,file,body,created_at) VALUES(?,'a.go','body',1)`, sessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO session_project_associations(session_id,project_path) VALUES(?,'/associated')`, sessionID); err != nil {
		t.Fatal(err)
	}
	mutations := []struct {
		name  string
		query string
		args  []any
	}{
		{"session", `UPDATE sessions SET title='changed' WHERE id=?`, []any{sessionID}},
		{"message", `UPDATE messages SET content='changed' WHERE session_id=?`, []any{sessionID}},
		{"trash", `UPDATE trashed_sessions SET trashed_at=2 WHERE session_id=?`, []any{sessionID}},
		{"comment", `UPDATE diff_comments SET body='changed' WHERE session_id=?`, []any{sessionID}},
		{"association", `UPDATE session_project_associations SET project_path='/changed' WHERE session_id=?`, []any{sessionID}},
	}
	for _, mutation := range mutations {
		t.Run(mutation.name, func(t *testing.T) {
			var before int64
			if err := st.DB().QueryRowContext(ctx, `SELECT revision FROM export_revision WHERE id=1`).Scan(&before); err != nil {
				t.Fatal(err)
			}
			if _, err := st.DB().ExecContext(ctx, mutation.query, mutation.args...); err != nil {
				t.Fatal(err)
			}
			var after int64
			if err := st.DB().QueryRowContext(ctx, `SELECT revision FROM export_revision WHERE id=1`).Scan(&after); err != nil {
				t.Fatal(err)
			}
			if after <= before {
				t.Fatalf("export revision did not advance: %d -> %d", before, after)
			}
		})
	}
}

func TestExportRevisionTracksInsertUpdateDeleteForEveryExportedTable(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	sessionID, err := st.CreateSession(ctx, "revision", "/workspace", "m")
	if err != nil {
		t.Fatal(err)
	}
	deleteSessionID, err := st.CreateSession(ctx, "delete", "/workspace", "m")
	if err != nil {
		t.Fatal(err)
	}
	promptCommentID, err := st.AddDiffComment(ctx, DiffComment{SessionID: sessionID, File: "prompt.go", Line: 1, Body: "prompt reference"})
	if err != nil {
		t.Fatal(err)
	}
	var promptMessageSeq int
	if err := st.DB().QueryRowContext(ctx, `SELECT message_seq FROM diff_comment_prompts WHERE session_id=? AND comment_id=?`, sessionID, promptCommentID).Scan(&promptMessageSeq); err != nil {
		t.Fatal(err)
	}
	verify := func(name string, mutate func() error) {
		t.Helper()
		var before int64
		if err := st.DB().QueryRowContext(ctx, `SELECT revision FROM export_revision WHERE id=1`).Scan(&before); err != nil {
			t.Fatal(err)
		}
		if err := mutate(); err != nil {
			t.Fatalf("%s mutation: %v", name, err)
		}
		var after int64
		if err := st.DB().QueryRowContext(ctx, `SELECT revision FROM export_revision WHERE id=1`).Scan(&after); err != nil {
			t.Fatal(err)
		}
		if after <= before {
			t.Fatalf("%s mutation did not advance revision: %d -> %d", name, before, after)
		}
	}
	exec := func(query string, args ...any) error {
		_, err := st.DB().ExecContext(ctx, query, args...)
		return err
	}
	verify("sessions insert", func() error {
		_, err := st.CreateSession(ctx, "inserted", "/workspace", "m")
		return err
	})
	verify("sessions update", func() error { return exec(`UPDATE sessions SET title='updated' WHERE id=?`, sessionID) })
	verify("sessions delete", func() error { return exec(`DELETE FROM sessions WHERE id=?`, deleteSessionID) })
	verify("messages insert", func() error {
		return exec(`INSERT INTO messages(session_id,seq,role,created_at) VALUES(?,1,'user',1)`, sessionID)
	})
	verify("messages update", func() error { return exec(`UPDATE messages SET content='updated' WHERE session_id=?`, sessionID) })
	if err := exec(`DELETE FROM diff_comment_prompts WHERE session_id=? AND comment_id=?`, sessionID, promptCommentID); err != nil {
		t.Fatal(err)
	}
	verify("comment prompt reference insert", func() error {
		return exec(`INSERT INTO diff_comment_prompts(session_id,comment_id,message_seq) VALUES(?,?,?)`, sessionID, promptCommentID, promptMessageSeq)
	})
	verify("comment prompt reference update", func() error {
		return exec(`UPDATE diff_comment_prompts SET message_seq=? WHERE session_id=? AND comment_id=?`, promptMessageSeq, sessionID, promptCommentID)
	})
	verify("comment prompt reference delete", func() error {
		return exec(`DELETE FROM diff_comment_prompts WHERE session_id=? AND comment_id=?`, sessionID, promptCommentID)
	})
	verify("messages delete", func() error { return exec(`DELETE FROM messages WHERE session_id=?`, sessionID) })
	verify("trash insert", func() error {
		return exec(`INSERT INTO trashed_sessions(session_id,trashed_at) VALUES(?,1)`, sessionID)
	})
	verify("trash update", func() error { return exec(`UPDATE trashed_sessions SET trashed_at=2 WHERE session_id=?`, sessionID) })
	verify("trash delete", func() error { return exec(`DELETE FROM trashed_sessions WHERE session_id=?`, sessionID) })
	verify("comments insert", func() error {
		return exec(`INSERT INTO diff_comments(session_id,file,body,created_at) VALUES(?,'a.go','body',1)`, sessionID)
	})
	verify("comments update", func() error { return exec(`UPDATE diff_comments SET body='updated' WHERE session_id=?`, sessionID) })
	verify("comments delete", func() error { return exec(`DELETE FROM diff_comments WHERE session_id=?`, sessionID) })
	verify("association insert", func() error {
		return exec(`INSERT INTO session_project_associations(session_id,project_path) VALUES(?,'/associated')`, sessionID)
	})
	verify("association update", func() error {
		return exec(`UPDATE session_project_associations SET project_path='/updated' WHERE session_id=?`, sessionID)
	})
	verify("association delete", func() error { return exec(`DELETE FROM session_project_associations WHERE session_id=?`, sessionID) })
}

func TestImportPreservesDiffCommentPromptIdentityAfterIDCollision(t *testing.T) {
	ctx := context.Background()
	src := openTemp(t)
	defer src.Close()
	sessionID, err := src.CreateSession(ctx, "source", "/source", "m")
	if err != nil {
		t.Fatal(err)
	}
	commentID, err := src.AddDiffComment(ctx, DiffComment{SessionID: sessionID, File: "main.go", Line: 3, Body: "source comment", Code: "line"})
	if err != nil {
		t.Fatal(err)
	}
	exp, err := src.Export(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}

	dst := openTemp(t)
	defer dst.Close()
	otherSession, err := dst.CreateSession(ctx, "existing", "/existing", "m")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dst.AddDiffComment(ctx, DiffComment{SessionID: otherSession, File: "other.go", Line: 1, Body: "occupy source ID"}); err != nil {
		t.Fatal(err)
	}
	newID, err := dst.Import(ctx, exp)
	if err != nil {
		t.Fatal(err)
	}
	comments, err := dst.ListDiffComments(ctx, newID, "")
	if err != nil || len(comments) != 1 {
		t.Fatalf("imported comments = %+v, %v", comments, err)
	}
	if comments[0].ID == commentID {
		t.Fatalf("fixture did not force comment ID collision: imported id %d", comments[0].ID)
	}
	history, err := dst.History(ctx, newID)
	if err != nil || len(history) != 1 {
		t.Fatalf("imported history = %+v, %v", history, err)
	}
	want := DiffCommentPrompt(DiffComment{ID: comments[0].ID, File: "main.go", Line: 3, Side: "new", Author: "", Body: "source comment", Code: "line"})
	if history[0].Content != want {
		t.Fatalf("comment prompt = %q, want %q", history[0].Content, want)
	}
}

func TestImportRemapsEditedDiffCommentPromptIdentityAfterIDCollision(t *testing.T) {
	ctx := context.Background()
	src := openTemp(t)
	defer src.Close()
	sessionID, err := src.CreateSession(ctx, "source", "/source", "m")
	if err != nil {
		t.Fatal(err)
	}
	commentID, err := src.AddDiffComment(ctx, DiffComment{SessionID: sessionID, File: "main.go", Line: 3, Body: "original comment", Code: "original line"})
	if err != nil {
		t.Fatal(err)
	}
	originalPrompt := DiffCommentPrompt(DiffComment{ID: commentID, File: "main.go", Line: 3, Side: "new", Body: "original comment", Code: "original line"})
	lookalikePrompt := DiffCommentPrompt(DiffComment{ID: commentID, File: "user-message.go", Line: 1, Side: "new", Body: "user-authored lookalike", Code: "user text"})
	if err := src.AppendMessages(ctx, sessionID, []provider.Message{{Role: provider.RoleUser, Content: lookalikePrompt}}); err != nil {
		t.Fatal(err)
	}
	comment, err := src.GetDiffComment(ctx, sessionID, commentID)
	if err != nil {
		t.Fatal(err)
	}
	comment.File = "renamed.go"
	comment.Line = 8
	comment.Body = "edited comment"
	comment.Code = "edited line"
	if updated, err := src.UpdateDiffComment(ctx, comment, comment.Version); err != nil || !updated {
		t.Fatalf("update comment = %t, %v", updated, err)
	}
	exp, err := src.Export(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(exp.DiffCommentPromptRefs) != 1 || exp.DiffCommentPromptRefs[0].CommentID != commentID || exp.DiffCommentPromptRefs[0].MessageIndex != 0 {
		t.Fatalf("comment prompt references = %+v; want only the generated prompt at index 0", exp.DiffCommentPromptRefs)
	}

	dst := openTemp(t)
	defer dst.Close()
	otherSession, err := dst.CreateSession(ctx, "existing", "/existing", "m")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dst.AddDiffComment(ctx, DiffComment{SessionID: otherSession, File: "other.go", Line: 1, Body: "occupy source ID"}); err != nil {
		t.Fatal(err)
	}
	newID, err := dst.Import(ctx, exp)
	if err != nil {
		t.Fatal(err)
	}
	comments, err := dst.ListDiffComments(ctx, newID, "")
	if err != nil || len(comments) != 1 || comments[0].ID == commentID {
		t.Fatalf("imported comments = %+v, %v; want one remapped ID", comments, err)
	}
	history, err := dst.History(ctx, newID)
	if err != nil || len(history) != 2 {
		t.Fatalf("imported history = %+v, %v", history, err)
	}
	wantPrompt := strings.Replace(originalPrompt, fmt.Sprintf("Review comment #%d on ", commentID), fmt.Sprintf("Review comment #%d on ", comments[0].ID), 1)
	if history[0].Content != wantPrompt {
		t.Fatalf("historical comment prompt = %q, want remapped historical text %q", history[0].Content, wantPrompt)
	}
	if history[1].Content != lookalikePrompt {
		t.Fatalf("unrelated user message changed during import: got %q, want %q", history[1].Content, lookalikePrompt)
	}
}

func TestDiffCommentPromptReferenceMigrationKeepsLegacyExactMatch(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "legacy.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	sessionID, err := st.CreateSession(ctx, "legacy", "/legacy", "m")
	if err != nil {
		t.Fatal(err)
	}
	commentID, err := st.AddDiffComment(ctx, DiffComment{SessionID: sessionID, File: "main.go", Line: 1, Body: "legacy comment"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `DELETE FROM diff_comment_prompts WHERE session_id=? AND comment_id=?`, sessionID, commentID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `DROP TABLE diff_comment_prompts`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `DELETE FROM schema_migrations WHERE version=8`); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	exp, err := reopened.Export(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(exp.DiffCommentPromptRefs) != 1 || exp.DiffCommentPromptRefs[0].CommentID != commentID || exp.DiffCommentPromptRefs[0].MessageIndex != 0 {
		t.Fatalf("legacy prompt references after migration = %+v, want exact generated prompt", exp.DiffCommentPromptRefs)
	}
}

func TestDiffCommentPromptReferencesEnforceSessionAndMessageUniqueness(t *testing.T) {
	ctx := context.Background()
	st := openTemp(t)
	defer st.Close()

	sessionA, err := st.CreateSession(ctx, "A", "/A", "m")
	if err != nil {
		t.Fatal(err)
	}
	sessionB, err := st.CreateSession(ctx, "B", "/B", "m")
	if err != nil {
		t.Fatal(err)
	}
	commentA, err := st.AddDiffComment(ctx, DiffComment{SessionID: sessionA, File: "a.go", Line: 1, Body: "A"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.AddDiffComment(ctx, DiffComment{SessionID: sessionB, File: "b.go", Line: 1, Body: "B"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO diff_comment_prompts(session_id,comment_id,message_seq) VALUES(?,?,?)`, sessionB, commentA, 1); err == nil {
		t.Fatal("cross-session comment reference succeeded")
	}
	commentB2, err := st.AddDiffComment(ctx, DiffComment{SessionID: sessionB, File: "b2.go", Line: 2, Body: "B2"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO diff_comment_prompts(session_id,comment_id,message_seq) VALUES(?,?,?)`, sessionB, commentB2, 0); err == nil {
		t.Fatal("duplicate message reference succeeded")
	}
}

func TestImportRegistersAssociatedProject(t *testing.T) {
	ctx := context.Background()
	src := openTemp(t)
	defer src.Close()
	sessionID, err := src.CreateSession(ctx, "associated", "/workspace", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := src.SetProjectAssociation(ctx, sessionID, "/associated-project"); err != nil {
		t.Fatal(err)
	}
	exp, err := src.Export(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	dst := openTemp(t)
	defer dst.Close()
	newID, err := dst.Import(ctx, exp)
	if err != nil {
		t.Fatal(err)
	}
	path, found, err := dst.GetProjectAssociation(ctx, newID)
	if err != nil || !found || path != "/associated-project" {
		t.Fatalf("association = %q, %t, %v", path, found, err)
	}
	if _, err := dst.GetProject(ctx, path); err != nil {
		t.Fatalf("associated project was not registered: %v", err)
	}
}

func TestImportPreservesTokensAndTimestamps(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()

	id, err := st.CreateSession(ctx, "t", "/x", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddUsage(ctx, id, 10, 5); err != nil {
		t.Fatal(err)
	}
	src, err := st.GetSession(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	exp, err := st.Export(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	newID, err := st.Import(ctx, exp)
	if err != nil {
		t.Fatal(err)
	}
	got, err := st.GetSession(ctx, newID)
	if err != nil {
		t.Fatal(err)
	}
	if got.TokensIn != 10 || got.TokensOut != 5 {
		t.Fatalf("tokens not preserved: %d/%d", got.TokensIn, got.TokensOut)
	}
	if got.CreatedAt != src.CreatedAt {
		t.Fatalf("created_at not preserved: %d != %d", got.CreatedAt, src.CreatedAt)
	}
}

func TestImportRollsBackSessionWhenProjectRegistrationFails(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()

	if _, err := st.DB().ExecContext(ctx, `CREATE TRIGGER reject_project BEFORE INSERT ON projects BEGIN SELECT RAISE(ABORT, 'injected project failure'); END`); err != nil {
		t.Fatal(err)
	}

	_, err := st.Import(ctx, &Export{
		Session:  Session{Title: "partial import", CWD: "/missing-project", Model: "m"},
		Messages: []provider.Message{{Role: provider.RoleUser, Content: "preserve me"}},
	})
	if err == nil {
		t.Fatal("expected injected project registration failure")
	}

	sessions, messages, err := st.Counts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if sessions != 0 || messages != 0 {
		t.Fatalf("partial import left %d sessions and %d messages", sessions, messages)
	}
}

func TestImportRollsBackProjectUpdateWhenMessageInsertFails(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()

	if _, err := st.DB().ExecContext(ctx, `INSERT INTO projects(path,name,favorite,created_at,last_used) VALUES('/existing-project','keep name',1,10,20)`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `CREATE TRIGGER reject_message BEFORE INSERT ON messages BEGIN SELECT RAISE(ABORT, 'injected message failure'); END`); err != nil {
		t.Fatal(err)
	}

	_, err := st.Import(ctx, &Export{
		Session:  Session{Title: "partial import", CWD: "/existing-project", Model: "m"},
		Messages: []provider.Message{{Role: provider.RoleUser, Content: "preserve me"}},
	})
	if err == nil {
		t.Fatal("expected injected message insert failure")
	}

	sessions, messages, err := st.Counts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if sessions != 0 || messages != 0 {
		t.Fatalf("partial import left %d sessions and %d messages", sessions, messages)
	}
	var name string
	var favorite, createdAt, lastUsed int64
	if err := st.DB().QueryRowContext(ctx, `SELECT name,favorite,created_at,last_used FROM projects WHERE path='/existing-project'`).Scan(&name, &favorite, &createdAt, &lastUsed); err != nil {
		t.Fatal(err)
	}
	if name != "keep name" || favorite != 1 || createdAt != 10 || lastUsed != 20 {
		t.Fatalf("failed import changed project: name=%q favorite=%d created_at=%d last_used=%d", name, favorite, createdAt, lastUsed)
	}
}

func TestImportPreservesSessionModeAndFlags(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()

	exp := &Export{Session: Session{
		Title: "archived build", Model: "m", Mode: "build", Pinned: true, Archived: true,
		TokensIn: 17, TokensOut: 9, CreatedAt: 10, UpdatedAt: 20,
	}}
	id, err := st.Import(ctx, exp)
	if err != nil {
		t.Fatal(err)
	}
	got, err := st.GetSession(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode != exp.Session.Mode || got.Pinned != exp.Session.Pinned || got.Archived != exp.Session.Archived {
		t.Fatalf("imported session flags = mode %q pinned %t archived %t", got.Mode, got.Pinned, got.Archived)
	}
}

func TestBackupAndVerify(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()

	id, err := st.CreateSession(ctx, "t", "/x", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(ctx, id, []provider.Message{{Role: provider.RoleUser, Content: "hi"}}); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "backup.db")
	if err := st.Backup(ctx, dest); err != nil {
		t.Fatal(err)
	}
	if err := VerifySQLite(dest); err != nil {
		t.Fatal(err)
	}
	if err := st.Backup(ctx, dest); err == nil {
		t.Fatal("expected refusal to overwrite an existing backup")
	}
	b, err := Open(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if _, err := b.GetSession(context.Background(), id); err != nil {
		t.Fatalf("backup is missing the session: %v", err)
	}
}

func TestIsDatabaseBackupContent(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()

	if _, err := st.CreateSession(ctx, "t", "/x", "m"); err != nil {
		t.Fatal(err)
	}
	backupPath := filepath.Join(t.TempDir(), "renamed-copy.data")
	if err := st.Backup(ctx, backupPath); err != nil {
		t.Fatal(err)
	}
	backupData, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatal(err)
	}
	if !IsDatabaseBackupContent(ctx, backupData) {
		t.Fatal("renamed CreateCode backup was not recognized")
	}

	ordinaryPath := filepath.Join(t.TempDir(), "project.db")
	db, err := sql.Open("sqlite", ordinaryPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE sessions(id TEXT); CREATE TABLE messages(body TEXT); CREATE TABLE temporary_session_operations(operation_hash TEXT);`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	ordinaryData, err := os.ReadFile(ordinaryPath)
	if err != nil {
		t.Fatal(err)
	}
	if IsDatabaseBackupContent(ctx, ordinaryData) {
		t.Fatal("ordinary project SQLite file was classified as a CreateCode backup")
	}
	if IsDatabaseBackupContent(ctx, []byte("SQLite format 3\x00\nCREATE TABLE sessions\nCREATE TABLE messages\ntemporary_session_operations")) {
		t.Fatal("non-database content was classified as a CreateCode backup")
	}
}

func TestCounts(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "t", "/x", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(ctx, id, []provider.Message{{Role: provider.RoleUser, Content: "hi"}}); err != nil {
		t.Fatal(err)
	}
	s, m, err := st.Counts(ctx)
	if err != nil || s != 1 || m != 1 {
		t.Fatalf("counts = %d/%d, err = %v", s, m, err)
	}
}
