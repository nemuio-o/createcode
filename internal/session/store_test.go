package session

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
)

func openTemp(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestCreateAppendHistory(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()

	id, err := st.CreateSession(ctx, "t", "/x", "m")
	if err != nil {
		t.Fatal(err)
	}
	msgs := []provider.Message{
		{Role: provider.RoleUser, Content: "hi"},
		{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{{ID: "1", Type: "function", Function: provider.FunctionCall{Name: "read", Arguments: "{}"}}}},
		{Role: provider.RoleTool, ToolCallID: "1", Name: "read", Content: "file contents"},
		{Role: provider.RoleAssistant, Content: "done"},
	}
	if err := st.AppendMessages(ctx, id, msgs); err != nil {
		t.Fatal(err)
	}
	got, err := st.History(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("history len = %d", len(got))
	}
	if len(got[1].ToolCalls) != 1 || got[1].ToolCalls[0].Function.Name != "read" {
		t.Fatalf("tool calls = %+v", got[1].ToolCalls)
	}
	if got[2].ToolCallID != "1" || got[2].Content != "file contents" {
		t.Fatalf("tool message = %+v", got[2])
	}
	if got[3].Content != "done" {
		t.Fatalf("final = %q", got[3].Content)
	}
}

func TestListAndGet(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()

	id, err := st.CreateSession(ctx, "hello", "/x", "m")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetSession(ctx, id); err != nil {
		t.Fatal(err)
	}
	list, err := st.ListSessions(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %v, err = %v", list, err)
	}
	if list[0].Title != "hello" {
		t.Fatalf("title = %q", list[0].Title)
	}
}

func TestArchiveHidesAndRestores(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()

	a, err := st.CreateSession(ctx, "keep", "/x", "m")
	if err != nil {
		t.Fatal(err)
	}
	b, err := st.CreateSession(ctx, "hide", "/x", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetArchived(ctx, b, true); err != nil {
		t.Fatal(err)
	}
	list, err := st.ListSessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != a {
		t.Fatalf("active list = %+v", list)
	}
	got, err := st.GetSession(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Archived {
		t.Fatalf("GetSession archived = false")
	}
	arch, err := st.ListArchivedSessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(arch) != 1 || arch[0].ID != b || !arch[0].Archived {
		t.Fatalf("archived list = %+v", arch)
	}
	if err := st.SetArchived(ctx, b, false); err != nil {
		t.Fatal(err)
	}
	list, err = st.ListSessions(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("after restore list = %v, err = %v", list, err)
	}
	arch, err = st.ListArchivedSessions(ctx)
	if err != nil || len(arch) != 0 {
		t.Fatalf("archived after restore = %v, err = %v", arch, err)
	}
}

func TestArchiveMigrationOnLegacyDB(t *testing.T) {
	p := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", p)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE sessions (
		id TEXT PRIMARY KEY, title TEXT NOT NULL DEFAULT '', cwd TEXT NOT NULL DEFAULT '',
		model TEXT NOT NULL DEFAULT '', tokens_in INTEGER NOT NULL DEFAULT 0,
		tokens_out INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL)`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO sessions(id,title,created_at,updated_at) VALUES('old','legacy',1,1)`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	st, err := Open(p)
	if err != nil {
		t.Fatalf("migrate legacy db: %v", err)
	}
	defer st.Close()
	ctx := context.Background()
	list, err := st.ListSessions(ctx)
	if err != nil || len(list) != 1 || list[0].Archived {
		t.Fatalf("legacy list = %+v, err = %v", list, err)
	}
	if err := st.SetArchived(ctx, "old", true); err != nil {
		t.Fatal(err)
	}
	arch, err := st.ListArchivedSessions(ctx)
	if err != nil || len(arch) != 1 {
		t.Fatalf("legacy archived = %+v, err = %v", arch, err)
	}
	// The projects table is also created on a legacy database.
	if _, err := st.ListProjects(ctx); err != nil {
		t.Fatalf("legacy ListProjects: %v", err)
	}
	if err := st.UpsertProject(ctx, "/legacy/repo", "legacy"); err != nil {
		t.Fatalf("legacy UpsertProject: %v", err)
	}
}

func TestProjectsTrackSessions(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()

	if _, err := st.CreateSession(ctx, "a", "/repo/one", "m"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertProject(ctx, "/repo/one", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateSession(ctx, "b", "/repo/one", "m"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateSession(ctx, "c", "/repo/two", "m"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertProject(ctx, "/repo/two", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateSession(ctx, "d", "", "m"); err != nil {
		t.Fatal(err)
	}
	list, err := st.ListProjects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("projects = %+v (want 2; empty cwd must not be tracked)", list)
	}
	byPath := map[string]Project{}
	for _, p := range list {
		byPath[p.Path] = p
	}
	if byPath["/repo/one"].Sessions != 2 {
		t.Fatalf("/repo/one sessions = %d, want 2", byPath["/repo/one"].Sessions)
	}
	if byPath["/repo/two"].Sessions != 1 {
		t.Fatalf("/repo/two sessions = %d, want 1", byPath["/repo/two"].Sessions)
	}
}

func TestCreateSessionDoesNotAutomaticallyRegisterProject(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()

	if _, err := st.CreateSession(ctx, "temporary work", "C:/CreateCode/temp/session-a", "m"); err != nil {
		t.Fatal(err)
	}
	projects, err := st.ListProjects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(projects) != 0 {
		t.Fatalf("CreateSession registered a project: %+v", projects)
	}
}

func TestCreateProjectSessionTracksWorkspaceAtomically(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	cwd := filepath.Join(t.TempDir(), "repo")
	id, err := st.CreateProjectSession(context.Background(), "project task", cwd, "model")
	if err != nil {
		t.Fatal(err)
	}
	sess, err := st.GetSession(context.Background(), id)
	if err != nil || sess.CWD != cwd {
		t.Fatalf("session = %+v err=%v", sess, err)
	}
	projects, err := st.ListProjects(context.Background())
	if err != nil || len(projects) != 1 || projects[0].Path != cwd {
		t.Fatalf("projects = %+v err=%v", projects, err)
	}
}

func TestTemporarySessionOperationIsDurableAndBoundToInput(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "session.db")
	root := filepath.Join(t.TempDir(), "workspaces")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	first, err := st.CreateTemporarySession(context.Background(), "op-hash", "request-hash", root, "task", "model", "owner-a")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	st, err = Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	second, err := st.CreateTemporarySession(context.Background(), "op-hash", "request-hash", root, "task", "model", "owner-a")
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != first.ID || second.CWD != first.CWD {
		t.Fatalf("replayed operation created a different session: first=%+v second=%+v", first, second)
	}
	reserved, err := st.GetTemporarySessionByOperation(context.Background(), "op-hash")
	if err != nil || reserved == nil || reserved.ID != first.ID || reserved.CWD != first.CWD {
		t.Fatalf("temporary session lookup = %+v, err=%v", reserved, err)
	}
	missing, err := st.GetTemporarySessionByOperation(context.Background(), "missing-operation")
	if err != nil || missing != nil {
		t.Fatalf("missing temporary session lookup = %+v, err=%v", missing, err)
	}
	if _, err := st.CreateTemporarySession(context.Background(), "op-hash", "request-hash", root, "task", "model", "owner-b"); !errors.Is(err, ErrTemporarySessionOwnerMismatch) {
		t.Fatalf("replay from different owner error = %v", err)
	}
	if _, err := st.CreateTemporarySession(context.Background(), "op-hash", "changed-request", root, "changed", "model", "owner-a"); !errors.Is(err, ErrTemporarySessionRequestMismatch) {
		t.Fatalf("changed request error = %v", err)
	}
	projects, err := st.ListProjects(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(projects) != 0 {
		t.Fatalf("temporary session was registered as a project: %+v", projects)
	}
}

func TestTemporaryWorkspaceOwnerMatchesPathAliases(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "managed")
	sess, err := st.CreateTemporarySession(ctx, "owner-op", "owner-request", root, "task", "model", "owner-a")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sess.CWD, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Dir(sess.CWD) + string(filepath.Separator) + "." + string(filepath.Separator) + filepath.Base(sess.CWD)
	owner, temporary, err := st.TemporaryWorkspaceOwner(ctx, alias)
	if err != nil || !temporary || owner != sess.ID {
		t.Fatalf("temporary owner for path alias = %q %v %v, want %q true nil", owner, temporary, err, sess.ID)
	}
	if runtime.GOOS == "windows" {
		owner, temporary, err = st.TemporaryWorkspaceOwner(ctx, strings.ToUpper(sess.CWD))
		if err != nil || !temporary || owner != sess.ID {
			t.Fatalf("temporary owner for case alias = %q %v %v, want %q true nil", owner, temporary, err, sess.ID)
		}
	}
}

func TestTemporaryWorkspaceOwnerRecognizesOnlyResolvedDescendants(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	managedRoot := filepath.Join(t.TempDir(), "managed")
	sess, err := st.CreateTemporarySession(ctx, "owner-descendant", "request-descendant", managedRoot, "task", "model", "owner-a")
	if err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(sess.CWD, "src")
	if err := os.MkdirAll(inside, 0700); err != nil {
		t.Fatal(err)
	}
	check := func(path string, wantOwner string, wantTemporary bool) {
		t.Helper()
		owner, temporary, err := st.TemporaryWorkspaceOwner(ctx, path)
		if err != nil || owner != wantOwner || temporary != wantTemporary {
			t.Errorf("TemporaryWorkspaceOwner(%q) = %q, %v, %v; want %q, %v, nil", path, owner, temporary, err, wantOwner, wantTemporary)
		}
	}
	check(sess.CWD, sess.ID, true)
	check(filepath.Join(sess.CWD, ".", "src"), sess.ID, true)
	check(filepath.Join(sess.CWD, "src", ".."), sess.ID, true)
	check(filepath.Join(sess.CWD, "..", "sibling"), "", false)
	check(sess.CWD+"-sibling", "", false)

	outside := t.TempDir()
	linkOutside := filepath.Join(sess.CWD, "outside-link")
	if createDirectoryLink(t, linkOutside, outside) {
		check(linkOutside, "", false)
		check(sess.CWD+string(filepath.Separator)+"outside-link"+string(filepath.Separator)+".."+string(filepath.Separator)+"src", "", false)
	}
	linkInside := filepath.Join(sess.CWD, "inside-link")
	if createDirectoryLink(t, linkInside, inside) {
		check(linkInside, sess.ID, true)
	}
	if runtime.GOOS == "windows" {
		check(strings.ToUpper(filepath.Join(sess.CWD, "src")), sess.ID, true)
		check(strings.ReplaceAll(filepath.Join(sess.CWD, "src"), `\`, "/"), sess.ID, true)
	}
}

func createDirectoryLink(t *testing.T, link, target string) bool {
	t.Helper()
	if err := os.Symlink(target, link); err == nil {
		return true
	} else if runtime.GOOS != "windows" {
		t.Logf("directory symlink creation unavailable; link case skipped: %v", err)
		return false
	}
	quote := func(path string) string { return strings.ReplaceAll(path, "'", "''") }
	script := "$ErrorActionPreference='Stop'; New-Item -ItemType Junction -Path '" + quote(link) + "' -Target '" + quote(target) + "' | Out-Null"
	if output, err := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script).CombinedOutput(); err != nil {
		t.Logf("directory junction creation unavailable; link case skipped: %v: %s", err, output)
		return false
	}
	return true
}

func TestProjectAssociationIsSeparateFromSessionWorkspace(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "temporary", "C:/CreateCode/workspaces/ses_0123456789abcdef", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertProject(ctx, "C:/projects/repo", "repo"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetProjectAssociation(ctx, id, "C:/projects/repo"); err != nil {
		t.Fatal(err)
	}
	path, set, err := st.GetProjectAssociation(ctx, id)
	if err != nil || !set || path != "C:/projects/repo" {
		t.Fatalf("association = %q %v %v", path, set, err)
	}
	sess, err := st.GetSession(ctx, id)
	if err != nil || sess.CWD != "C:/CreateCode/workspaces/ses_0123456789abcdef" {
		t.Fatalf("association changed cwd: session=%+v err=%v", sess, err)
	}
	if err := st.DeleteProjectAssociation(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, set, err := st.GetProjectAssociation(ctx, id); err != nil || set {
		t.Fatalf("association remains after clear: set=%v err=%v", set, err)
	}
}

func TestProjectFavoriteRenameDelete(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()

	if _, err := st.CreateSession(ctx, "a", "/repo/one", "m"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertProject(ctx, "/repo/one", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateSession(ctx, "b", "/repo/two", "m"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertProject(ctx, "/repo/two", ""); err != nil {
		t.Fatal(err)
	}
	// Favorites sort first.
	if err := st.SetProjectFavorite(ctx, "/repo/one", true); err != nil {
		t.Fatal(err)
	}
	list, err := st.ListProjects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Path != "/repo/one" || !list[0].Favorite {
		t.Fatalf("favorite order = %+v", list)
	}
	// A later upsert without a name keeps the stored name and the favorite flag.
	if err := st.UpsertProject(ctx, "/repo/one", "one"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertProject(ctx, "/repo/one", ""); err != nil {
		t.Fatal(err)
	}
	p, err := st.GetProject(ctx, "/repo/one")
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "one" || !p.Favorite {
		t.Fatalf("after upsert = %+v (name/favorite must be preserved)", p)
	}
	// Missing project errors.
	if err := st.SetProjectFavorite(ctx, "/nope", true); err == nil {
		t.Fatal("expected error favoring a missing project")
	}
	if err := st.DeleteProject(ctx, "/nope"); err == nil {
		t.Fatal("expected error deleting a missing project")
	}
	// Delete removes the project but keeps its sessions.
	if err := st.DeleteProject(ctx, "/repo/one"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetProject(ctx, "/repo/one"); err == nil {
		t.Fatal("project still present after delete")
	}
	if got, err := st.ListSessions(ctx); err != nil || len(got) != 2 {
		t.Fatalf("sessions after project delete = %v, err = %v", got, err)
	}
}

func TestReopenKeepsData(t *testing.T) {
	p := filepath.Join(t.TempDir(), "t.db")
	st, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.CreateSession(context.Background(), "x", "/", "m")
	if err != nil {
		t.Fatal(err)
	}
	st.Close()

	st2, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	if _, err := st2.GetSession(context.Background(), id); err != nil {
		t.Fatalf("reopen lost the session: %v", err)
	}
}

func TestAppendEmptyIsNoop(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	if err := st.AppendMessages(context.Background(), "nope", nil); err != nil {
		t.Fatal(err)
	}
}

func TestSearchFindsMessages(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	a, _ := st.CreateSession(ctx, "a", "/", "m")
	b, _ := st.CreateSession(ctx, "b", "/", "m")
	_ = st.AppendMessages(ctx, a, []provider.Message{{Role: provider.RoleUser, Content: "find the needle here"}})
	_ = st.AppendMessages(ctx, b, []provider.Message{{Role: provider.RoleUser, Content: "just hay"}})
	hits, err := st.Search(ctx, "needle", 10)
	if err != nil || len(hits) != 1 || hits[0].SessionID != a {
		t.Fatalf("hits = %+v, err = %v", hits, err)
	}
}

func TestSearchFiltered(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	a, _ := st.CreateSession(ctx, "a", "/", "m")
	b, _ := st.CreateSession(ctx, "b", "/", "m")
	_ = st.AppendMessages(ctx, a, []provider.Message{
		{Role: provider.RoleUser, Content: "needle one"},
		{Role: provider.RoleAssistant, Content: "needle two"},
	})
	_ = st.AppendMessages(ctx, b, []provider.Message{
		{Role: provider.RoleUser, Content: "needle three"},
	})
	all, err := st.SearchFiltered(ctx, "needle", SearchOptions{})
	if err != nil || len(all) != 3 {
		t.Fatalf("all = %+v, err = %v", all, err)
	}
	bySession, err := st.SearchFiltered(ctx, "needle", SearchOptions{SessionID: b})
	if err != nil || len(bySession) != 1 || bySession[0].SessionID != b {
		t.Fatalf("bySession = %+v, err = %v", bySession, err)
	}
	byRole, err := st.SearchFiltered(ctx, "needle", SearchOptions{Role: "assistant"})
	if err != nil || len(byRole) != 1 || byRole[0].Role != "assistant" {
		t.Fatalf("byRole = %+v, err = %v", byRole, err)
	}
	lim, err := st.SearchFiltered(ctx, "needle", SearchOptions{Limit: 2})
	if err != nil || len(lim) != 2 {
		t.Fatalf("limit = %+v, err = %v", lim, err)
	}
	past, err := st.SearchFiltered(ctx, "needle", SearchOptions{Since: time.Now().Add(-time.Hour).UnixMilli()})
	if err != nil || len(past) != 3 {
		t.Fatalf("since(past) = %+v, err = %v", past, err)
	}
	future, err := st.SearchFiltered(ctx, "needle", SearchOptions{Since: time.Now().Add(time.Hour).UnixMilli()})
	if err != nil || len(future) != 0 {
		t.Fatalf("since(future) = %+v, err = %v", future, err)
	}
}

func TestSearchDocumentsIndexesSourcesAndPaginates(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "日本語 session title", "/repo/α", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(ctx, id, []provider.Message{{Role: provider.RoleUser, Content: "Error: needle needle 東京"}}); err != nil {
		t.Fatal(err)
	}
	// "oldest" orders by updated_at in milliseconds, then by id. Both writes can
	// land in the same millisecond on a fast disk, so let the clock move on to
	// keep the message strictly older than the log.
	for start := time.Now().UnixMilli(); time.Now().UnixMilli() == start; {
		time.Sleep(time.Millisecond)
	}
	if _, err := st.AppendEvent(ctx, id, "tool", `{"output":"needle log 東京"}`); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertProject(ctx, "/repo/α", "Project Needle"); err != nil {
		t.Fatal(err)
	}
	got, cursor, more, err := st.SearchDocuments(ctx, "NEEDLE", SearchRequest{Kinds: []string{"message", "log"}, SessionID: id, Limit: 1, Sort: "oldest"})
	if err != nil || len(got) != 1 || !more || cursor == "" || got[0].Kind != "message" || got[0].SessionID != id || got[0].Seq == nil || got[0].MatchCount != 2 {
		t.Fatalf("first page = %+v, cursor=%q more=%v err=%v", got, cursor, more, err)
	}
	second, next, more, err := st.SearchDocuments(ctx, "needle", SearchRequest{Kinds: []string{"message", "log"}, SessionID: id, Limit: 1, Sort: "oldest", Cursor: cursor})
	if err != nil || len(second) != 1 || second[0].Kind != "log" || second[0].EventID == nil || more || next != "" {
		t.Fatalf("second page = %+v, cursor=%q more=%v err=%v", second, next, more, err)
	}
	project, _, _, err := st.SearchDocuments(ctx, "α", SearchRequest{Kinds: []string{"project"}})
	if err != nil || len(project) != 1 || project[0].ProjectPath != "/repo/α" {
		t.Fatalf("project result = %+v, err=%v", project, err)
	}
	sessions, _, _, err := st.SearchDocuments(ctx, "日本語", SearchRequest{Kinds: []string{"session"}})
	if err != nil || len(sessions) != 1 || sessions[0].SessionID != id {
		t.Fatalf("session result = %+v, err=%v", sessions, err)
	}
	if err := st.UpdateMessageContent(ctx, id, 0, "changed"); err != nil {
		t.Fatal(err)
	}
	var needsRebuild int
	if err := st.DB().QueryRowContext(ctx, `SELECT needs_rebuild FROM search_index_health WHERE id=1`).Scan(&needsRebuild); err != nil || needsRebuild != 0 {
		t.Fatalf("ordinary source update marked index corrupt: needs_rebuild=%d err=%v", needsRebuild, err)
	}
	updated, _, _, err := st.SearchDocuments(ctx, "needle", SearchRequest{Kinds: []string{"message"}, SessionID: id})
	if err != nil || len(updated) != 0 {
		t.Fatalf("stale indexed message = %+v, err=%v", updated, err)
	}
	if err := st.UpdateMessageContent(ctx, id, 0, "ÄRGER with 東京 and needle"); err != nil {
		t.Fatal(err)
	}
	unicodeHit, _, _, err := st.SearchDocuments(ctx, "ärger", SearchRequest{Kinds: []string{"message"}, SessionID: id})
	if err != nil || len(unicodeHit) != 1 {
		t.Fatalf("unicode casefold result = %+v, err=%v", unicodeHit, err)
	}
	shortHit, _, _, err := st.SearchDocuments(ctx, "東", SearchRequest{Kinds: []string{"message"}, SessionID: id})
	if err != nil || len(shortHit) != 1 {
		t.Fatalf("short query result = %+v, err=%v", shortHit, err)
	}
	if _, err := st.DB().ExecContext(ctx, `DELETE FROM search_ngrams WHERE doc_id=?`, unicodeHit[0].ID); err != nil {
		t.Fatal(err)
	}
	rebuilt, _, _, err := st.SearchDocuments(ctx, "ärger", SearchRequest{Kinds: []string{"message"}, SessionID: id})
	if err != nil || len(rebuilt) != 1 {
		t.Fatalf("corrupt gram index was not detected and rebuilt: %+v, err=%v", rebuilt, err)
	}
	if _, err := st.DB().ExecContext(ctx, `DROP TABLE search_ngrams`); err != nil {
		t.Fatal(err)
	}
	if err := st.ensureSearchIndex(ctx); err != nil {
		t.Fatalf("startup index rebuild after missing table: %v", err)
	}
	reopened, _, _, err := st.SearchDocuments(ctx, "ärger", SearchRequest{Kinds: []string{"message"}, SessionID: id})
	if err != nil || len(reopened) != 1 {
		t.Fatalf("startup-rebuilt result = %+v, err=%v", reopened, err)
	}
	if _, _, _, err := st.SearchDocuments(ctx, strings.Repeat("x", 513), SearchRequest{}); err == nil {
		t.Fatal("oversized query should return a controlled validation error")
	} else {
		var validation *SearchValidationError
		if !errors.As(err, &validation) {
			t.Fatalf("oversized query error = %T %v", err, err)
		}
	}
}

func TestSearchIndexesDurableToolIntentText(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	sid, err := st.CreateSession(ctx, "run", "/repo", "m")
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.DB().ExecContext(ctx, `CREATE TABLE tool_intent(id TEXT PRIMARY KEY,run_id TEXT NOT NULL,session_id TEXT NOT NULL,tool TEXT NOT NULL,actor TEXT NOT NULL DEFAULT '',started_at INTEGER NOT NULL,outcome TEXT,ended_at INTEGER)`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.DB().ExecContext(ctx, `INSERT INTO tool_intent(id,run_id,session_id,tool,actor,started_at,outcome,ended_at) VALUES('ti_1','run_1',?,'file_write','assistant',10,'completed',20)`, sid)
	if err != nil {
		t.Fatal(err)
	}
	got, _, _, err := st.SearchDocuments(ctx, "file_write", SearchRequest{SessionID: sid, Kinds: []string{"log"}})
	if err != nil || len(got) != 1 || got[0].ID != "intent:ti_1" || got[0].EventID != nil || got[0].IntentID != "ti_1" || got[0].RunID != "run_1" || got[0].Tool != "file_write" || got[0].Actor != "assistant" || got[0].Outcome != "completed" {
		t.Fatalf("intent search = %+v err=%v", got, err)
	}
	if err := st.RebuildSearchIndex(ctx); err != nil {
		t.Fatal(err)
	}
	got, _, _, err = st.SearchDocuments(ctx, "completed", SearchRequest{SessionID: sid, Kinds: []string{"log"}})
	if err != nil || len(got) != 1 || got[0].ID != "intent:ti_1" {
		t.Fatalf("rebuilt intent search = %+v err=%v", got, err)
	}
}

func TestSearchSessionMoveUpdatesAllSearchOwnership(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	sid, err := st.CreateSession(ctx, "moving", "/project-a", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(ctx, sid, []provider.Message{{Role: provider.RoleUser, Content: "ownership-marker"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendEvent(ctx, sid, "tool", `{"output":"ownership-marker"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `CREATE TABLE tool_intent(id TEXT PRIMARY KEY,run_id TEXT NOT NULL,session_id TEXT NOT NULL,tool TEXT NOT NULL,actor TEXT NOT NULL DEFAULT '',started_at INTEGER NOT NULL,outcome TEXT,ended_at INTEGER)`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `INSERT INTO tool_intent(id,run_id,session_id,tool,actor,started_at,outcome,ended_at) VALUES('move-intent','run','`+sid+`','ownership-marker','assistant',1,'completed',2)`); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := st.SearchDocuments(ctx, "ownership-marker", SearchRequest{Project: "/project-a", Limit: 50}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `UPDATE sessions SET cwd='/project-b' WHERE id=?`, sid); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"message", "log"} {
		old, _, _, err := st.SearchDocuments(ctx, "ownership-marker", SearchRequest{Project: "/project-a", Kinds: []string{kind}, Limit: 50})
		if err != nil || len(old) != 0 {
			t.Fatalf("old project retained %s results: %+v err=%v", kind, old, err)
		}
		current, _, _, err := st.SearchDocuments(ctx, "ownership-marker", SearchRequest{Project: "/project-b", Kinds: []string{kind}, Limit: 50})
		want := 1
		if kind == "log" {
			want = 2
		}
		if err != nil || len(current) != want {
			t.Fatalf("new project %s results = %+v err=%v", kind, current, err)
		}
	}
	if err := st.RebuildSearchIndex(ctx); err != nil {
		t.Fatal(err)
	}
	current, _, _, err := st.SearchDocuments(ctx, "ownership-marker", SearchRequest{Project: "/project-b", Kinds: []string{"log"}, Limit: 50})
	if err != nil || len(current) != 2 || current[0].ProjectPath != "/project-b" || current[1].ProjectPath != "/project-b" {
		t.Fatalf("rebuilt intent ownership = %+v err=%v", current, err)
	}
}

func TestSearchSnippetUsesFieldThatMatched(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	if err := st.UpsertProject(ctx, "/workspace/path", "Display Name Needle"); err != nil {
		t.Fatal(err)
	}
	hits, _, _, err := st.SearchDocuments(ctx, "needle", SearchRequest{Kinds: []string{"project"}, Limit: 10})
	if err != nil || len(hits) != 1 || !strings.Contains(strings.ToLower(hits[0].Snippet), "needle") {
		t.Fatalf("title match snippet = %+v err=%v", hits, err)
	}
}

func TestTokenUsage(t *testing.T) {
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
	if err := st.AddUsage(ctx, id, 1, 2); err != nil {
		t.Fatal(err)
	}
	in, out, err := st.Usage(ctx, id)
	if err != nil || in != 11 || out != 7 {
		t.Fatalf("usage = %d/%d, err = %v", in, out, err)
	}
	ti, to, err := st.TotalUsage(ctx)
	if err != nil || ti != 11 || to != 7 {
		t.Fatalf("total = %d/%d, err = %v", ti, to, err)
	}
}

func TestAgentCRUD(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()

	if _, err := st.CreateAgent(ctx, "reviewer", "m1", "/repo", "plan", "be careful"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAgent(ctx, "reviewer", "m2", "", "", ""); err == nil {
		t.Fatal("duplicate agent name must fail")
	}
	def, err := st.GetAgent(ctx, "reviewer")
	if err != nil {
		t.Fatal(err)
	}
	if def.Model != "m1" || def.CWD != "/repo" || def.Mode != "plan" || def.System != "be careful" {
		t.Fatalf("agent = %+v", def)
	}
	if _, err := st.GetAgent(ctx, "missing"); err == nil {
		t.Fatal("expected an error for a missing agent")
	}

	list, err := st.ListAgents(ctx)
	if err != nil || len(list) != 1 || list[0].Name != "reviewer" {
		t.Fatalf("list = %+v, err = %v", list, err)
	}
	if err := st.UpdateAgent(ctx, "reviewer", "m3", "/other", "build", "s2"); err != nil {
		t.Fatal(err)
	}
	def, _ = st.GetAgent(ctx, "reviewer")
	if def.Model != "m3" || def.CWD != "/other" || def.Mode != "build" || def.System != "s2" {
		t.Fatalf("updated agent = %+v", def)
	}
	if err := st.UpdateAgent(ctx, "missing", "m", "", "", ""); err == nil {
		t.Fatal("expected an error updating a missing agent")
	}
	if err := st.DeleteAgent(ctx, "reviewer"); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteAgent(ctx, "reviewer"); err == nil {
		t.Fatal("expected an error deleting a missing agent")
	}
}

func TestAgentUpdateIfMatchProtectsAChangedDefinition(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	if _, err := st.CreateAgent(ctx, "reviewer", "m1", "/repo", "plan", "v1"); err != nil {
		t.Fatal(err)
	}
	initial, err := st.GetAgent(ctx, "reviewer")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateAgentIfMatch(ctx, "reviewer", "m2", "/repo", "build", "v2", initial.UpdatedAt); err != nil {
		t.Fatal(err)
	}
	updated, err := st.GetAgent(ctx, "reviewer")
	if err != nil || updated.UpdatedAt <= initial.UpdatedAt {
		t.Fatalf("updated_at did not advance: initial=%d updated=%d err=%v", initial.UpdatedAt, updated.UpdatedAt, err)
	}
	if err := st.UpdateAgentIfMatch(ctx, "reviewer", "m3", "/repo", "plan", "stale", initial.UpdatedAt); !errors.Is(err, ErrAgentConflict) {
		t.Fatalf("stale update error = %v, want ErrAgentConflict", err)
	}
	unchanged, err := st.GetAgent(ctx, "reviewer")
	if err != nil || unchanged.Model != "m2" || unchanged.System != "v2" {
		t.Fatalf("stale write changed agent: %+v err=%v", unchanged, err)
	}
	if err := st.UpdateAgentIfMatch(ctx, "missing", "m", "", "", "", initial.UpdatedAt); !errors.Is(err, ErrAgentNotFound) {
		t.Fatalf("missing agent update error = %v, want ErrAgentNotFound", err)
	}
}

func TestAgentMigrationIdempotent(t *testing.T) {
	p := filepath.Join(t.TempDir(), "t.db")
	st, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAgent(context.Background(), "a", "m", "", "", ""); err != nil {
		t.Fatal(err)
	}
	st.Close()

	// Reopening runs the migration again on an existing database.
	st2, err := Open(p)
	if err != nil {
		t.Fatalf("reopen (re-migrate) failed: %v", err)
	}
	defer st2.Close()
	list, err := st2.ListAgents(context.Background())
	if err != nil || len(list) != 1 || list[0].Name != "a" {
		t.Fatalf("list after reopen = %+v, err = %v", list, err)
	}
}

func TestDeleteAndPurgeSessions(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "del.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	id1, err := st.CreateSession(ctx, "keep", "/a", "m")
	if err != nil {
		t.Fatal(err)
	}
	id2, err := st.CreateSession(ctx, "drop", "/a", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(ctx, id2, []provider.Message{{Role: provider.RoleUser, Content: "hi"}}); err != nil {
		t.Fatal(err)
	}

	// DeleteSession removes the row and cascades its messages.
	n, err := st.DeleteSession(ctx, id2)
	if err != nil || n != 1 {
		t.Fatalf("delete = %d, err = %v", n, err)
	}
	if h, err := st.History(ctx, id2); err != nil || len(h) != 0 {
		t.Fatalf("messages not cascaded: %v, err = %v", h, err)
	}
	if n, _ := st.DeleteSession(ctx, "nope"); n != 0 {
		t.Fatalf("delete unknown = %d, want 0", n)
	}

	// Purge removes sessions older than the cutoff.
	got, err := st.PurgeSessionsBefore(ctx, time.Now().Add(time.Hour).UnixMilli())
	if err != nil || got != 1 {
		t.Fatalf("purge = %d, err = %v", got, err)
	}
	list, err := st.ListSessions(ctx)
	if err != nil || len(list) != 0 {
		t.Fatalf("sessions remain after purge: %v, err = %v", list, err)
	}
	_ = id1
}

func TestAgentNotFoundSentinel(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	if _, err := st.GetAgent(ctx, "nope"); !errors.Is(err, ErrAgentNotFound) {
		t.Fatalf("GetAgent(missing) err = %v, want ErrAgentNotFound", err)
	}
	if err := st.UpdateAgent(ctx, "nope", "m", "", "", ""); !errors.Is(err, ErrAgentNotFound) {
		t.Fatalf("UpdateAgent(missing) err = %v, want ErrAgentNotFound", err)
	}
	if err := st.DeleteAgent(ctx, "nope"); !errors.Is(err, ErrAgentNotFound) {
		t.Fatalf("DeleteAgent(missing) err = %v, want ErrAgentNotFound", err)
	}
}

func TestTrashAndRestore(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	a, err := st.CreateSession(ctx, "a", "/", "m")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateSession(ctx, "b", "/", "m"); err != nil {
		t.Fatal(err)
	}

	if err := st.SetTrashed(ctx, a); err != nil {
		t.Fatalf("SetTrashed: %v", err)
	}
	list, _ := st.ListSessions(ctx)
	for _, s := range list {
		if s.ID == a {
			t.Fatalf("trashed session still in ListSessions")
		}
	}
	tr, _ := st.ListTrashedSessions(ctx)
	if len(tr) != 1 || tr[0].ID != a {
		t.Fatalf("trashed = %+v", tr)
	}

	if n, err := st.Untrash(ctx, a); err != nil || n != 1 {
		t.Fatalf("Untrash = %d, err=%v", n, err)
	}
	tr, _ = st.ListTrashedSessions(ctx)
	if len(tr) != 0 {
		t.Fatalf("trash not empty after restore: %+v", tr)
	}

	if err := st.SetTrashed(ctx, a); err != nil {
		t.Fatal(err)
	}
	n, err := st.PurgeTrashed(ctx)
	if err != nil || n != 1 {
		t.Fatalf("PurgeTrashed = %d, err=%v", n, err)
	}
	list, _ = st.ListSessions(ctx)
	for _, s := range list {
		if s.ID == a {
			t.Fatalf("purged session still present")
		}
	}

	if err := st.SetTrashed(ctx, "missing"); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("SetTrashed(missing) err = %v, want ErrSessionNotFound", err)
	}

	// A hard delete of a trashed session must not leave an orphan trash row.
	b, err := st.CreateSession(ctx, "b2", "/", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetTrashed(ctx, b); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeleteSession(ctx, b); err != nil {
		t.Fatal(err)
	}
	if tr, _ := st.ListTrashedSessions(ctx); len(tr) != 0 {
		t.Fatalf("orphan trash rows after hard delete: %+v", tr)
	}
}
