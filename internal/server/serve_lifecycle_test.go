package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/buildinfo"
	"github.com/nemuio-o/createcode/internal/core"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/session"
	"github.com/nemuio-o/createcode/internal/workflow"
	"github.com/nemuio-o/createcode/internal/worktree"
)

func TestStorageEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	if _, err := s.st.CreateSession(context.Background(), "one", "/tmp", "m"); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	got := getJSON(t, ts.URL+"/api/v1/storage")
	if got["sessions"] != float64(1) {
		t.Fatalf("storage = %+v", got)
	}
	if _, ok := got["db_bytes"]; !ok {
		t.Fatalf("db_bytes missing: %+v", got)
	}
	if _, ok := got["observed_at"].(string); !ok {
		t.Fatalf("observed_at missing: %+v", got)
	}
	volume, ok := got["disk_volume"].(map[string]any)
	if !ok || volume["total_bytes"] == nil || volume["free_bytes"] == nil || volume["available_bytes"] == nil {
		t.Fatalf("database volume capacity missing: %+v", got)
	}
}

func TestAboutEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	got := getJSON(t, ts.URL+"/api/v1/about")
	if got["apiVersion"] != apiVersion {
		t.Fatalf("about = %+v", got)
	}
}

func TestUsageEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.st.CreateSession(ctx, "one", "/tmp", "m")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	global := getJSON(t, ts.URL+"/api/v1/usage")
	if global["sessions"] != float64(1) {
		t.Fatalf("global usage = %+v", global)
	}
	perSession := getJSON(t, ts.URL+"/api/v1/usage?session="+id)
	if perSession["session"] != id {
		t.Fatalf("session usage = %+v", perSession)
	}
}

func TestExportImportRoundTrip(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.st.CreateSession(ctx, "portable", "/tmp", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.AppendMessages(ctx, id, []provider.Message{{Role: provider.RoleUser, Content: "hi"}}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/sessions/" + id + "/export")
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(payload) == 0 {
		t.Fatalf("export status = %d body=%s", resp.StatusCode, payload)
	}

	imp, err := postIdem(t, ts.URL+"/api/v1/sessions/import", string(payload))
	if err != nil {
		t.Fatal(err)
	}
	imp.Body.Close()
	if imp.StatusCode != http.StatusCreated {
		t.Fatalf("import status = %d", imp.StatusCode)
	}
	list, err := s.st.ListSessions(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("sessions after import = %d, %v", len(list), err)
	}
}

func TestBackupEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	t.Chdir(t.TempDir())
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := postIdem(t, ts.URL+"/api/v1/backup", `{"dest":"backup.db"}`)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("backup status = %d", resp.StatusCode)
	}
	if _, err := os.Stat("backup.db"); err != nil {
		t.Fatalf("backup file missing: %v", err)
	}

	bad, err := postIdem(t, ts.URL+"/api/v1/backup", `{"dest":"../escape.db"}`)
	if err != nil {
		t.Fatal(err)
	}
	bad.Body.Close()
	if bad.StatusCode != http.StatusBadRequest {
		t.Fatalf("traversal backup status = %d, want 400", bad.StatusCode)
	}
}

func TestBackupExportEndpointStreamsVerifiedDatabase(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	tempDir := t.TempDir()
	t.Setenv("TMP", tempDir)
	t.Setenv("TEMP", tempDir)
	ctx := context.Background()
	sessionID, err := s.st.CreateSession(ctx, "backup export", t.TempDir(), "model")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/backup/export")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("backup export status = %d, body=%s", resp.StatusCode, data)
	}
	if resp.Header.Get("Cache-Control") != "no-store, private" {
		t.Fatalf("cache-control = %q", resp.Header.Get("Cache-Control"))
	}
	if resp.Header.Get("Content-Type") != "application/vnd.sqlite3" || !strings.Contains(resp.Header.Get("Content-Disposition"), ".db\"") {
		t.Fatalf("download headers = %#v", resp.Header)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(data)
	if got := resp.Header.Get("X-Content-SHA256"); got != hex.EncodeToString(digest[:]) {
		t.Fatalf("content digest = %q, want %x", got, digest)
	}
	downloadPath := filepath.Join(t.TempDir(), "download.db")
	if err := os.WriteFile(downloadPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := session.VerifySQLite(downloadPath); err != nil {
		t.Fatalf("downloaded backup failed integrity check: %v", err)
	}
	copyStore, err := session.Open(downloadPath)
	if err != nil {
		t.Fatal(err)
	}
	defer copyStore.Close()
	if got, err := copyStore.GetSession(ctx, sessionID); err != nil || got == nil || got.Title != "backup export" {
		t.Fatalf("downloaded backup session = %#v, %v", got, err)
	}
	assertTempDirEmpty(t, tempDir)
}

func TestBackupExportEndpointRequiresAdminScope(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/backup/export", nil)
	ctx := context.WithValue(req.Context(), authCtxKey{}, authInfo{subject: "reader", scopes: map[string]bool{"read": true}})
	rec := httptest.NewRecorder()
	s.handleBackupExport(rec, req.WithContext(ctx))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("backup export status = %d, want 403", rec.Code)
	}
}

func TestBackupVerifyUploadAcceptsValidSQLiteAndReturnsDigest(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	source := filepath.Join(t.TempDir(), "synthetic-backup.db")
	tempDir := t.TempDir()
	t.Setenv("TMP", tempDir)
	t.Setenv("TEMP", tempDir)
	if err := s.st.Backup(context.Background(), source); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/backup/verify-upload", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/vnd.sqlite3")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var result struct {
		OK    bool   `json:"ok"`
		Bytes int64  `json:"bytes"`
		SHA   string `json:"sha256"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(data)
	if resp.StatusCode != http.StatusOK || !result.OK || result.Bytes != int64(len(data)) || result.SHA != hex.EncodeToString(digest[:]) {
		t.Fatalf("verify-upload = %d %#v", resp.StatusCode, result)
	}
	assertTempDirEmpty(t, tempDir)
}

func TestBackupVerifyUploadRejectsInvalidFileAndNonAdmin(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	tempDir := t.TempDir()
	t.Setenv("TMP", tempDir)
	t.Setenv("TEMP", tempDir)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	invalid, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/backup/verify-upload", strings.NewReader("not a SQLite database"))
	if err != nil {
		t.Fatal(err)
	}
	invalid.Header.Set("Content-Type", "application/vnd.sqlite3")
	resp, err := http.DefaultClient.Do(invalid)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity || strings.Contains(string(body), os.TempDir()) {
		t.Fatalf("invalid backup response = %d %s", resp.StatusCode, body)
	}
	assertTempDirEmpty(t, tempDir)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/backup/verify-upload", strings.NewReader("synthetic"))
	req.Header.Set("Content-Type", "application/vnd.sqlite3")
	ctx := context.WithValue(req.Context(), authCtxKey{}, authInfo{subject: "reader", scopes: map[string]bool{"read": true}})
	rec := httptest.NewRecorder()
	s.handleBackupVerifyUpload(rec, req.WithContext(ctx))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin verify-upload status = %d, want 403", rec.Code)
	}
	assertTempDirEmpty(t, tempDir)
}

func TestBackupVerifyUploadRejectsUnsupportedTypeAndOversize(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	tempDir := t.TempDir()
	t.Setenv("TMP", tempDir)
	t.Setenv("TEMP", tempDir)
	wrongType := httptest.NewRequest(http.MethodPost, "/api/v1/backup/verify-upload", strings.NewReader("x"))
	wrongType.Header.Set("Content-Type", "application/json")
	wrongTypeRec := httptest.NewRecorder()
	s.handleBackupVerifyUpload(wrongTypeRec, wrongType)
	if wrongTypeRec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("wrong content type status = %d, want 415", wrongTypeRec.Code)
	}
	assertTempDirEmpty(t, tempDir)

	oversized := httptest.NewRequest(http.MethodPost, "/api/v1/backup/verify-upload", strings.NewReader("x"))
	oversized.Header.Set("Content-Type", "application/vnd.sqlite3")
	oversized.ContentLength = maxBackupUploadBytes + 1
	oversizedRec := httptest.NewRecorder()
	s.handleBackupVerifyUpload(oversizedRec, oversized)
	if oversizedRec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized backup status = %d, want 413", oversizedRec.Code)
	}
	assertTempDirEmpty(t, tempDir)
}

func assertTempDirEmpty(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read temporary directory: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("temporary backup data was retained: %v", entries)
	}
}

func TestDoctorEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	got := getJSON(t, ts.URL+"/api/v1/doctor")
	if got["ok"] != true {
		t.Fatalf("doctor ok = %+v", got)
	}
	checks, _ := got["checks"].([]any)
	if len(checks) == 0 {
		t.Fatalf("no checks: %+v", got)
	}
}

func TestWorktreesEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/worktrees", nil))
	if rec.Code != http.StatusOK && rec.Code != http.StatusConflict {
		t.Fatalf("worktrees status = %d", rec.Code)
	}
}

func TestWorktreesEndpointUsesSelectedRepositoryAndReportsBoundedStatus(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	repo := filepath.Join(t.TempDir(), "repo with spaces")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init")
	for _, name := range []string{"tracked.txt", "second.txt"} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte("base\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("add", ".")
	run("-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "-m", "base")
	worktreePath := filepath.Join(filepath.Dir(repo), "agent worktree")
	run("worktree", "add", "-b", "cc/agent", worktreePath)
	if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("staged\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "tracked.txt")
	if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("unstaged too\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "new.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worktreePath, "second.txt"), []byte("agent edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := newTestServer(t, 2, time.Second)
	query := url.Values{"cwd": []string{repo}}
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/worktrees?"+query.Encode(), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("selected worktrees status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var response struct {
		Items     []worktreeStatusItem `json:"items"`
		Truncated bool                 `json:"truncated"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Truncated || len(response.Items) != 2 || !response.Items[0].Current || !sameWorktreePath(response.Items[0].Path, repo) {
		t.Fatalf("selected worktrees = %+v", response)
	}
	main := response.Items[0]
	if !main.StatusAvailable || main.ChangedFiles != 2 || main.StagedFiles != 1 || main.UnstagedFiles != 1 || main.UntrackedFiles != 1 {
		t.Fatalf("main worktree status = %+v", main)
	}
	agent := response.Items[1]
	if !sameWorktreePath(agent.Path, worktreePath) || agent.Current || agent.Branch != "cc/agent" || !agent.StatusAvailable || agent.ChangedFiles != 1 || agent.UnstagedFiles != 1 {
		t.Fatalf("agent worktree status = %+v", agent)
	}
	query.Set("includeAncestry", "1")
	rec = httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/worktrees?"+query.Encode(), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("worktree ancestry status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var graphResponse worktreeStatusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &graphResponse); err != nil {
		t.Fatal(err)
	}
	if graphResponse.Ancestry == nil || len(graphResponse.Ancestry.Nodes) != 2 || len(graphResponse.Ancestry.Edges) != 1 {
		t.Fatalf("worktree ancestry = %+v", graphResponse.Ancestry)
	}
	if edge := graphResponse.Ancestry.Edges[0]; edge.Relation != "same_head" || len(edge.OverlapPaths) != 0 {
		t.Fatalf("same-head worktrees = %+v", edge)
	}
	query.Set("includeAncestry", "true")
	rec = httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/worktrees?"+query.Encode(), nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid includeAncestry status = %d, want 400", rec.Code)
	}
	query.Del("includeAncestry")
	if err := os.RemoveAll(worktreePath); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/worktrees?"+query.Encode(), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("worktrees after a path disappears status = %d, body = %s", rec.Code, rec.Body.String())
	}
	response = struct {
		Items     []worktreeStatusItem `json:"items"`
		Truncated bool                 `json:"truncated"`
	}{}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	var missing worktreeStatusItem
	for _, item := range response.Items {
		if sameWorktreePath(item.Path, worktreePath) {
			missing = item
			break
		}
	}
	if missing.Path == "" || missing.StatusAvailable || missing.ChangedFiles != 0 || missing.StagedFiles != 0 || missing.UnstagedFiles != 0 || missing.UntrackedFiles != 0 || missing.ConflictFiles != 0 {
		t.Fatalf("unavailable worktree status was not kept unknown: %+v", missing)
	}
}

func TestPrioritizeAndLimitWorktreesKeepsCurrentEntryWithinCap(t *testing.T) {
	root := t.TempDir()
	entries := make([]worktree.Entry, 51)
	for i := range entries {
		entries[i] = worktree.Entry{Path: filepath.Join(root, strconv.Itoa(i))}
	}
	currentPath := filepath.Join(root, "50")
	got, truncated := prioritizeAndLimitWorktrees(entries, currentPath, 50)
	if !truncated || len(got) != 50 || !sameWorktreePath(got[0].Path, currentPath) {
		t.Fatalf("bounded worktrees = first %v entries, truncated=%v", len(got), truncated)
	}
	if sameWorktreePath(entries[0].Path, currentPath) {
		t.Fatal("prioritizing worktrees mutated the source slice")
	}
}

func TestTemplatesEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	got := getJSON(t, ts.URL+"/api/v1/templates")
	if _, ok := got["items"]; !ok {
		t.Fatalf("templates = %+v", got)
	}
}

func TestExtensionsEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	got := getJSON(t, ts.URL+"/api/v1/extensions")
	if _, ok := got["items"]; !ok {
		t.Fatalf("extensions = %+v", got)
	}
}

func TestWorkflowEndpoints(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	t.Chdir(dir)
	if _, err := workflow.Save(dir, workflow.Workflow{Name: "build", Steps: []string{"go build ./..."}}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	got := getJSON(t, ts.URL+"/api/v1/workflows")
	if items, _ := got["items"].([]any); len(items) != 1 {
		t.Fatalf("workflows = %+v", got)
	}
	one := getJSON(t, ts.URL+"/api/v1/workflows/build")
	if one["name"] != "build" {
		t.Fatalf("workflow = %+v", one)
	}
}

func TestSearchEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.st.CreateSession(ctx, "searchable", "/tmp", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.AppendMessages(ctx, id, []provider.Message{
		{Role: provider.RoleUser, Content: "a needle in the haystack"},
		{Role: provider.RoleAssistant, Content: "no match here"},
	}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	got := getJSON(t, ts.URL+"/api/v1/search?q=needle")
	if items, _ := got["items"].([]any); len(items) != 1 {
		t.Fatalf("search = %+v", got)
	}
	filtered := getJSON(t, ts.URL+"/api/v1/search?q=needle&role=assistant")
	if items, _ := filtered["items"].([]any); len(items) != 0 {
		t.Fatalf("role-filtered search = %+v", filtered)
	}
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/search", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing q status = %d, want 400", rec.Code)
	}
}

func TestSearchEndpointAppliesServerScopesAndReturnsStableCursor(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	a, err := s.st.CreateSession(ctx, "alpha", "/repo/a", "m")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.st.CreateSession(ctx, "beta", "/repo/b", "m")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{a, b} {
		if err := s.st.AppendMessages(ctx, id, []provider.Message{{Role: provider.RoleUser, Content: "shared phrase"}}); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	all := getJSON(t, ts.URL+"/api/v1/search?q=shared&types=message&sort=oldest&limit=1")
	items, ok := all["items"].([]any)
	if !ok || len(items) != 1 || all["hasMore"] != true || all["nextCursor"] == "" {
		t.Fatalf("first page = %+v", all)
	}
	cursor := all["nextCursor"].(string)
	second := getJSON(t, ts.URL+"/api/v1/search?q=shared&types=message&sort=oldest&limit=1&cursor="+url.QueryEscape(cursor))
	items, ok = second["items"].([]any)
	if !ok || len(items) != 1 || all["hasMore"] != true {
		t.Fatalf("second page = %+v", second)
	}
	scoped := getJSON(t, ts.URL+"/api/v1/search?q=shared&scope=session&session="+url.QueryEscape(a)+"&types=message")
	items, _ = scoped["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["sessionId"] != a {
		t.Fatalf("session scope = %+v", scoped)
	}
	bad := httptest.NewRecorder()
	s.handler().ServeHTTP(bad, httptest.NewRequest(http.MethodGet, "/api/v1/search?q=shared&scope=session", nil))
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("missing session scope status = %d", bad.Code)
	}
}

func TestSearchEndpointDistinguishesInvalidFilterFromIndexFailure(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.st.CreateSession(ctx, "target", "/repo", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.AppendMessages(ctx, id, []provider.Message{{Role: provider.RoleUser, Content: "indexed needle"}}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	badFilter, err := http.Get(ts.URL + "/api/v1/search?q=needle&sort=sideways")
	if err != nil {
		t.Fatal(err)
	}
	badFilter.Body.Close()
	if badFilter.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid filter status=%d", badFilter.StatusCode)
	}
	if _, err := s.st.DB().ExecContext(ctx, `DROP TABLE search_ngrams`); err != nil {
		t.Fatal(err)
	}
	failed, err := http.Get(ts.URL + "/api/v1/search?q=needle")
	if err != nil {
		t.Fatal(err)
	}
	failed.Body.Close()
	if failed.StatusCode != http.StatusInternalServerError {
		t.Fatalf("index error status=%d", failed.StatusCode)
	}
}

func TestSetupAndDevserverEndpoints(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	t.Chdir(t.TempDir())
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	setup := getJSON(t, ts.URL+"/api/v1/setup")
	if _, ok := setup["items"]; !ok {
		t.Fatalf("setup = %+v", setup)
	}
	dev := getJSON(t, ts.URL+"/api/v1/devserver")
	if _, ok := dev["found"]; !ok {
		t.Fatalf("devserver = %+v", dev)
	}
	if dev["found"] == true {
		if _, ok := dev["previewURL"]; !ok {
			t.Fatalf("previewURL missing when found: %+v", dev)
		}
	}
}

func TestBrowserEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	got := getJSON(t, ts.URL+"/api/v1/browser")
	if _, ok := got["available"]; !ok {
		t.Fatalf("browser = %+v", got)
	}
}

func TestAttachmentsEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/api/v1/attachments", "application/json", strings.NewReader(`{"paths":["note.txt"]}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("attachments status = %d", resp.StatusCode)
	}
	var got map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	items, _ := got["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("attachments = %+v", got)
	}
	if m, _ := items[0].(map[string]any); m["bytes"] != float64(5) {
		t.Fatalf("attachment bytes = %+v", items[0])
	}

	escape, err := http.Post(ts.URL+"/api/v1/attachments", "application/json", strings.NewReader(`{"paths":["../escape"]}`))
	if err != nil {
		t.Fatal(err)
	}
	escape.Body.Close()
	if escape.StatusCode != http.StatusBadRequest {
		t.Fatalf("escape status = %d, want 400", escape.StatusCode)
	}
}

func TestSupportEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	got := getJSON(t, ts.URL+"/api/v1/support")
	items, _ := got["items"].([]any)
	if len(items) == 0 {
		t.Fatalf("support = %+v", got)
	}
}

func TestReleasesEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	t.Chdir(dir)
	changelog := "## [1.2.0] - 2026-01-01\n- added a thing\n- fixed another\n"
	if err := os.WriteFile(filepath.Join(dir, "CHANGELOG.md"), []byte(changelog), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	got := getJSON(t, ts.URL+"/api/v1/releases")
	if got["current"] != buildinfo.Version {
		t.Fatalf("releases current = %+v", got)
	}
	items, _ := got["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("releases items = %+v", items)
	}
}

func TestParallelAndVoiceEndpoints(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	par := getJSON(t, ts.URL+"/api/v1/parallel")
	if max, ok := par["maxConcurrency"].(float64); !ok || int(max) != cap(s.sem) {
		t.Fatalf("parallel maxConcurrency = %v, want %d", par["maxConcurrency"], cap(s.sem))
	}
	voice := getJSON(t, ts.URL+"/api/v1/voice")
	if _, ok := voice["configured"]; !ok {
		t.Fatalf("voice = %+v", voice)
	}
}

func TestGithubEndpoints(t *testing.T) {
	s := newTestServer(t, 2, time.Second)

	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/github/runs", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("github runs without repo = %d, want 400", rec.Code)
	}

	// With no gh on PATH the endpoint reports the tool as unavailable.
	t.Setenv("PATH", "")
	t.Setenv("PATHEXT", "")
	rec = httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/github/runs?repo=o/r", nil))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("github runs without gh = %d, want 502", rec.Code)
	}
}

func TestBackupVerifyEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	t.Chdir(dir)
	if err := s.st.Backup(context.Background(), "copy.db"); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/api/v1/backup/verify", "application/json", strings.NewReader(`{"dest":"copy.db"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("verify status = %d", resp.StatusCode)
	}

	bad, err := http.Post(ts.URL+"/api/v1/backup/verify", "application/json", strings.NewReader(`{"dest":"missing.db"}`))
	if err != nil {
		t.Fatal(err)
	}
	bad.Body.Close()
	if bad.StatusCode != http.StatusBadGateway {
		t.Fatalf("verify missing status = %d, want 502", bad.StatusCode)
	}
}

func TestWorkflowRunEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	t.Chdir(dir)
	if _, err := workflow.Save(dir, workflow.Workflow{Name: "check", Steps: []string{"go env GOOS"}}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	post := func(body string) int {
		resp, err := http.Post(ts.URL+"/api/v1/workflows/check/run", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}
	if code := post(`{"dry_run":true}`); code != http.StatusOK {
		t.Fatalf("dry run status = %d", code)
	}
	if code := post(`{}`); code != http.StatusBadRequest {
		t.Fatalf("unconfirmed status = %d, want 400", code)
	}
	if code := post(`{"confirm":true}`); code != http.StatusOK {
		t.Fatalf("confirmed status = %d", code)
	}
}

func TestIsolateEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	got := getJSON(t, ts.URL+"/api/v1/isolate")
	if _, ok := got["available"]; !ok {
		t.Fatalf("isolate = %+v", got)
	}
}

func TestOpinionEndpoint(t *testing.T) {
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"my opinion"}}]}`)
	}))
	defer stub.Close()
	t.Setenv("CREATECODE_BASE_URL", stub.URL)
	t.Setenv("CREATECODE_API_KEY", "test-key")

	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/api/v1/opinion", "application/json",
		strings.NewReader(`{"prompt":"q","models":["m1"]}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("opinion status = %d", resp.StatusCode)
	}
	var got map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	items, _ := got["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("opinion = %+v", got)
	}
	if m, _ := items[0].(map[string]any); m["content"] != "my opinion" {
		t.Fatalf("opinion content = %+v", items[0])
	}

	bad, err := http.Post(ts.URL+"/api/v1/opinion", "application/json", strings.NewReader(`{"prompt":"q"}`))
	if err != nil {
		t.Fatal(err)
	}
	bad.Body.Close()
	if bad.StatusCode != http.StatusBadRequest {
		t.Fatalf("no models status = %d, want 400", bad.StatusCode)
	}
}

func TestRunPromptCoreContinuesUntilDoneAndPersistsPlan(t *testing.T) {
	workspace := t.TempDir()
	doneCmd := `if "%CREATECODE_TEST_DONE%"=="1" (exit /b 0) else (exit /b 1)`
	if runtime.GOOS != "windows" {
		doneCmd = `test "$CREATECODE_TEST_DONE" = "1"`
	}
	t.Setenv("CREATECODE_TEST_DONE", "")
	var requests atomic.Int32
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		call := requests.Add(1)
		if call == 2 {
			os.Setenv("CREATECODE_TEST_DONE", "1")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"local","model":"local","choices":[{"index":0,"message":{"role":"assistant","content":"turn"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`)
	}))
	defer providerServer.Close()
	t.Setenv("CREATECODE_BASE_URL", providerServer.URL)
	t.Setenv("CREATECODE_API_KEY", "local-test")
	t.Setenv("CREATECODE_MODEL", "local")

	s := newTestServer(t, 1, time.Second)
	session, err := s.st.CreateSession(context.Background(), "loop", workspace, "")
	if err != nil {
		t.Fatal(err)
	}
	runID, err := s.ledger.AdmitRun(context.Background(), session, "work", "plan", workspace, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	plan := promptPlan{
		Goal:     "finish the local loop",
		Done:     doneCmd,
		MaxTurns: 3,
	}
	ctx := withPromptPlan(core.ContextWithRunID(context.Background(), runID), plan)
	gotSession, reply, err := runPromptCore(ctx, s.st, s.live, s.agents, s.ledger, session, workspace, "work", "plan")
	if err != nil {
		t.Fatal(err)
	}
	if gotSession != session || reply != "turn" {
		t.Fatalf("result = (%q, %q), want (%q, %q)", gotSession, reply, session, "turn")
	}
	if got := requests.Load(); got != 2 {
		record, _ := s.ledger.GetRun(context.Background(), runID)
		t.Fatalf("provider requests = %d, want 2; record=%+v", got, record)
	}
	record, err := s.ledger.GetRun(context.Background(), runID)
	if err != nil {
		t.Fatal(err)
	}
	if record == nil || record.Status != run.StatusCompleted {
		t.Fatalf("run = %+v, want completed", record)
	}
	if record.Goal != plan.Goal || record.DoneCmd != plan.Done || record.MaxTurns != plan.MaxTurns || record.Turns != 2 || record.StopReason != core.StopDone {
		t.Fatalf("plan progress = %+v", record)
	}
}

func TestPromptEndpointAcceptsGoalPlanAndPersistsIt(t *testing.T) {
	workspace := t.TempDir()
	fake := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse {
		return chatText("done")
	})
	t.Setenv("CREATECODE_BASE_URL", fake.baseURL)
	t.Setenv("CREATECODE_API_KEY", "local-test")
	t.Setenv("CREATECODE_MODEL", "local")
	s := newTestServer(t, 1, time.Second)
	session, err := s.st.CreateSession(context.Background(), "endpoint loop", workspace, "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	bodyBytes, err := json.Marshal(map[string]any{
		"sessionID": session,
		"cwd":       workspace,
		"prompt":    "work",
		"goal":      "finish endpoint loop",
		"done":      "go env GOOS",
		"maxTurns":  2,
	})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := postIdem(t, ts.URL+"/api/v1/prompt", string(bodyBytes))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, body=%s", resp.StatusCode, data)
	}
	runs, err := s.ledger.ListRunsBySession(context.Background(), session, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 {
		t.Fatalf("runs = %+v, want one agent run", runs)
	}
	got := runs[0]
	if got.Goal != "finish endpoint loop" || got.DoneCmd != "go env GOOS" || got.MaxTurns != 2 || got.Turns != 1 || got.StopReason != core.StopDone {
		t.Fatalf("run plan = %+v", got)
	}
	if got.ParentRunID == "" {
		t.Fatal("sync queue execution did not link the Agent Run to its job")
	}
	parent, err := s.ledger.GetRun(context.Background(), got.ParentRunID)
	if err != nil || parent == nil || parent.Kind != run.KindJob || parent.Status != run.StatusCompleted {
		t.Fatalf("queue parent = %+v err=%v", parent, err)
	}
}

func TestPromptEndpointRejectsUnmetGoal(t *testing.T) {
	workspace := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("still working") })
	t.Setenv("CREATECODE_BASE_URL", fp.baseURL)
	t.Setenv("CREATECODE_API_KEY", "local-test")
	t.Setenv("CREATECODE_MODEL", "local")
	s := newTestServer(t, 1, time.Second)
	session, err := s.st.CreateSession(context.Background(), "incomplete goal", workspace, "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	bodyBytes, err := json.Marshal(map[string]any{
		"sessionID": session,
		"cwd":       workspace,
		"prompt":    "work",
		"goal":      "finish the task",
		"done":      "exit 1",
		"maxTurns":  1,
	})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := postIdem(t, ts.URL+"/api/v1/prompt", string(bodyBytes))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, body=%s", resp.StatusCode, data)
	}
	runs, err := s.ledger.ListRunsBySession(context.Background(), session, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].Status != run.StatusFailed || runs[0].StopReason != core.StopMaxTurns {
		t.Fatalf("run = %+v", runs)
	}
}

func TestPromptEndpointRejectsGoalPlanAboveTurnLimit(t *testing.T) {
	workspace := t.TempDir()
	s := newTestServer(t, 1, time.Second)
	session, err := s.st.CreateSession(context.Background(), "bounded goal turns", workspace, "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	bodyBytes, err := json.Marshal(map[string]any{
		"sessionID": session,
		"cwd":       workspace,
		"prompt":    "work",
		"goal":      "finish the task",
		"done":      "exit 0",
		"maxTurns":  101,
	})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := postIdem(t, ts.URL+"/api/v1/prompt", string(bodyBytes))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, body=%s", resp.StatusCode, data)
	}
	runs, err := s.ledger.ListRunsBySession(context.Background(), session, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 0 {
		t.Fatalf("invalid bounded goal created Runs: %+v", runs)
	}
}

func TestPromptEndpointRejectsCompletionCommandOutsideWorkspace(t *testing.T) {
	workspace := t.TempDir()
	outsidePath := filepath.Join(t.TempDir(), "outside-marker.txt")
	s := newTestServer(t, 1, time.Second)
	session, err := s.st.CreateSession(context.Background(), "external completion check", workspace, "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	bodyBytes, err := json.Marshal(map[string]any{
		"sessionID": session,
		"cwd":       workspace,
		"prompt":    "work",
		"goal":      "finish the task",
		"done":      "echo marker > \"" + outsidePath + "\"",
		"maxTurns":  2,
	})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := postIdem(t, ts.URL+"/api/v1/prompt", string(bodyBytes))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, body=%s; want 400", resp.StatusCode, data)
	}
	runs, err := s.ledger.ListRunsBySession(context.Background(), session, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 0 {
		t.Fatalf("rejected completion command created Runs: %+v", runs)
	}
	if _, err := os.Stat(outsidePath); !os.IsNotExist(err) {
		t.Fatalf("external marker exists or could not be checked: %v", err)
	}
}

func TestVoiceTranscribeEndpoint(t *testing.T) {
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/audio/transcriptions" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"text":"hello voice"}`)
	}))
	defer stub.Close()
	t.Setenv("CREATECODE_BASE_URL", stub.URL)
	t.Setenv("CREATECODE_API_KEY", "test-key")
	t.Setenv("CREATECODE_MODEL", "whisper-1")

	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	audio := base64.StdEncoding.EncodeToString([]byte("fake-audio"))
	resp, err := http.Post(ts.URL+"/api/v1/voice/transcribe", "application/json",
		strings.NewReader(`{"audio_base64":"`+audio+`","format":"wav"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("transcribe status = %d", resp.StatusCode)
	}
	var got map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got["text"] != "hello voice" {
		t.Fatalf("transcribe = %+v", got)
	}

	bad, err := http.Post(ts.URL+"/api/v1/voice/transcribe", "application/json", strings.NewReader(`{"audio_base64":""}`))
	if err != nil {
		t.Fatal(err)
	}
	bad.Body.Close()
	if bad.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty audio status = %d, want 400", bad.StatusCode)
	}
}

func TestBulkExportImport(t *testing.T) {
	src := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := src.st.CreateSession(ctx, "portable", "/tmp", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := src.st.SetProjectAssociation(ctx, id, "/projects/associated"); err != nil {
		t.Fatal(err)
	}
	if err := src.st.AppendMessages(ctx, id, []provider.Message{{Role: provider.RoleUser, Content: "hi"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := src.st.CreateSession(ctx, "portable second", "/tmp/second", "m"); err != nil {
		t.Fatal(err)
	}
	srcTS := httptest.NewServer(src.handler())
	defer srcTS.Close()

	resp, err := http.Get(srcTS.URL + "/api/v1/export")
	if err != nil {
		t.Fatal(err)
	}
	bundle, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(bundle) == 0 {
		t.Fatalf("export status = %d", resp.StatusCode)
	}

	dst := newTestServer(t, 2, time.Second)
	dstTS := httptest.NewServer(dst.handler())
	defer dstTS.Close()
	impReq, err := http.NewRequest(http.MethodPost, dstTS.URL+"/api/v1/import", strings.NewReader(string(bundle)))
	if err != nil {
		t.Fatal(err)
	}
	impReq.Header.Set("Content-Type", "application/json")
	impReq.Header.Set("Idempotency-Key", "bulk-import")
	imp, err := http.DefaultClient.Do(impReq)
	if err != nil {
		t.Fatal(err)
	}
	var imported struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(imp.Body).Decode(&imported); err != nil {
		imp.Body.Close()
		t.Fatal(err)
	}
	imp.Body.Close()
	if imp.StatusCode != http.StatusCreated {
		t.Fatalf("import status = %d", imp.StatusCode)
	}
	if len(imported.IDs) != 2 {
		t.Fatalf("imported IDs = %v, want 2 sessions", imported.IDs)
	}
	var importedID string
	for _, id := range imported.IDs {
		importedSession, err := dst.st.GetSession(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if importedSession.Title == "portable" {
			importedID = id
			break
		}
	}
	if importedID == "" {
		t.Fatal("imported session not found")
	}
	associationURL := dstTS.URL + "/api/v1/sessions/" + importedID + "/workspace-association"
	association, err := http.Get(associationURL)
	if err != nil {
		t.Fatal(err)
	}
	var associated struct {
		ProjectPath string `json:"projectPath"`
	}
	if err := json.NewDecoder(association.Body).Decode(&associated); err != nil {
		association.Body.Close()
		t.Fatal(err)
	}
	association.Body.Close()
	if association.StatusCode != http.StatusOK || associated.ProjectPath != "/projects/associated" {
		t.Fatalf("imported association = %q, status %d", associated.ProjectPath, association.StatusCode)
	}
	putAssociationReq, err := http.NewRequest(http.MethodPut, associationURL, strings.NewReader(`{"projectPath":"/projects/associated"}`))
	if err != nil {
		t.Fatal(err)
	}
	putAssociationResp, err := http.DefaultClient.Do(putAssociationReq)
	if err != nil {
		t.Fatal(err)
	}
	putAssociationResp.Body.Close()
	if putAssociationResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT imported association status = %d", putAssociationResp.StatusCode)
	}
	list, err := dst.st.ListSessions(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("imported sessions = %d, %v", len(list), err)
	}
	importedSession, err := dst.st.GetSession(ctx, importedID)
	if err != nil || importedSession.CWD != "/tmp" {
		t.Fatalf("project association changed imported CWD: %+v, %v", importedSession, err)
	}
}

func TestBulkImportRollsBackEntireBundleOnLaterFailure(t *testing.T) {
	dst := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(dst.handler())
	defer ts.Close()
	bundle := map[string]any{"items": []any{
		map[string]any{"session": map[string]any{"title": "first", "cwd": "/first", "model": "m"}},
		map[string]any{
			"session":            map[string]any{"title": "invalid second", "cwd": "/second", "model": "m"},
			"messages":           []any{map[string]any{"role": "user", "content": "hello"}},
			"message_created_at": []int{1, 2},
		},
	}}
	body, err := json.Marshal(bundle)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Post(ts.URL+"/api/v1/import", "application/json", strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("import status = %d, want %d", resp.StatusCode, http.StatusBadRequest)
	}
	sessions, messages, err := dst.st.Counts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if sessions != 0 || messages != 0 {
		t.Fatalf("failed bundle left %d sessions and %d messages, want none", sessions, messages)
	}
	var projects int
	if err := dst.st.DB().QueryRow(`SELECT COUNT(*) FROM projects WHERE path IN ('/first','/second')`).Scan(&projects); err != nil {
		t.Fatal(err)
	}
	if projects != 0 {
		t.Fatalf("failed bundle left %d imported projects, want none", projects)
	}
}

func TestBulkExportPagesIncludeArchivedAndTrashedSessions(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	activeID, err := s.st.CreateSession(ctx, "active", "/active", "m")
	if err != nil {
		t.Fatal(err)
	}
	archivedID, err := s.st.CreateSession(ctx, "archived", "/archived", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.SetArchived(ctx, archivedID, true); err != nil {
		t.Fatal(err)
	}
	trashedID, err := s.st.CreateSession(ctx, "trashed", "/trashed", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.SetTrashed(ctx, trashedID); err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	seen := map[string]bool{}
	var snapshot int64
	for offset := 0; offset < 3; offset++ {
		query := "limit=1&offset=" + strconv.Itoa(offset)
		if snapshot > 0 {
			query += "&snapshot=" + strconv.FormatInt(snapshot, 10)
		}
		resp, err := http.Get(ts.URL + "/api/v1/export?" + query)
		if err != nil {
			t.Fatal(err)
		}
		var page struct {
			Items []struct {
				Session struct {
					ID       string `json:"id"`
					Title    string `json:"title"`
					Archived bool   `json:"archived"`
				} `json:"session"`
				TrashedAt *int64 `json:"trashed_at"`
			} `json:"items"`
			Total      int   `json:"total"`
			Offset     int   `json:"offset"`
			Limit      int   `json:"limit"`
			Complete   bool  `json:"complete"`
			NextOffset *int  `json:"next_offset"`
			Snapshot   int64 `json:"snapshot"`
		}
		err = json.NewDecoder(resp.Body).Decode(&page)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if snapshot == 0 {
			snapshot = page.Snapshot
		} else if page.Snapshot != snapshot {
			t.Fatalf("page %d snapshot = %d, want %d", offset, page.Snapshot, snapshot)
		}
		if resp.StatusCode != http.StatusOK || len(page.Items) != 1 || page.Total != 3 || page.Offset != offset || page.Limit != 1 {
			t.Fatalf("page %d status=%d body=%+v", offset, resp.StatusCode, page)
		}
		item := page.Items[0]
		if seen[item.Session.ID] {
			t.Fatalf("duplicate session %q across pages", item.Session.ID)
		}
		seen[item.Session.ID] = true
		switch item.Session.ID {
		case activeID:
			if item.Session.Title != "active" || item.Session.Archived || item.TrashedAt != nil {
				t.Fatalf("active export metadata = %+v", item)
			}
		case archivedID:
			if item.Session.Title != "archived" || !item.Session.Archived || item.TrashedAt != nil {
				t.Fatalf("archived export metadata = %+v", item)
			}
		case trashedID:
			if item.Session.Title != "trashed" || item.TrashedAt == nil {
				t.Fatalf("trashed export metadata = %+v", item)
			}
		default:
			t.Fatalf("unexpected session %q", item.Session.ID)
		}
		if offset < 2 && (page.Complete || page.NextOffset == nil || *page.NextOffset != offset+1) {
			t.Fatalf("page %d does not advertise continuation: %+v", offset, page)
		}
		if offset == 2 && (!page.Complete || page.NextOffset != nil) {
			t.Fatalf("final page metadata = %+v", page)
		}
	}
	if len(seen) != 3 {
		t.Fatalf("exported %d sessions, want 3", len(seen))
	}
}

func TestBulkExportRequiresSnapshotForContinuation(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	if _, err := s.st.CreateSession(context.Background(), "session", "/workspace", "m"); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/api/v1/export?limit=1&offset=1")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("continuation without snapshot status = %d, want %d", resp.StatusCode, http.StatusBadRequest)
	}
}

func TestBulkExportRejectsContinuationAfterSessionMutation(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if _, err := s.st.CreateSession(ctx, "session", "/workspace", "m"); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	first, err := http.Get(ts.URL + "/api/v1/export?limit=1&offset=0")
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Snapshot int64 `json:"snapshot"`
	}
	err = json.NewDecoder(first.Body).Decode(&page)
	first.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if page.Snapshot <= 0 {
		t.Fatalf("missing export snapshot revision: %+v", page)
	}
	if _, err := s.st.CreateSession(ctx, "concurrent", "/workspace", "m"); err != nil {
		t.Fatal(err)
	}

	continued, err := http.Get(ts.URL + "/api/v1/export?limit=1&offset=1&snapshot=" + strconv.FormatInt(page.Snapshot, 10))
	if err != nil {
		t.Fatal(err)
	}
	continued.Body.Close()
	if continued.StatusCode != http.StatusConflict {
		t.Fatalf("continuation after mutation status = %d, want %d", continued.StatusCode, http.StatusConflict)
	}
}

func TestStorageMethodNotAllowed(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/storage", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}

func TestParallelDAGRun(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	t.Chdir(t.TempDir())
	s.runFn = func(_ context.Context, _ *run.LiveRegistry, _ *agentRegistry, _, _, prompt, _ string) (string, string, error) {
		return "", "ran:" + prompt, nil
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := postIdem(t, ts.URL+"/api/v1/parallel",
		`{"tasks":[{"id":"a","prompt":"pa"},{"id":"b","deps":["a"],"prompt":"pb"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("parallel POST = %d, want 200", resp.StatusCode)
	}
	var got struct {
		Results map[string]struct {
			Status string
			Output string
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Results["a"].Output != "ran:pa" || got.Results["b"].Output != "ran:pb" {
		t.Fatalf("parallel results = %+v", got.Results)
	}
	// A cyclic DAG is rejected before anything runs.
	bad, err := postIdem(t, ts.URL+"/api/v1/parallel", `{"tasks":[{"id":"a","deps":["b"]},{"id":"b","deps":["a"]}]}`)
	if err != nil {
		t.Fatal(err)
	}
	bad.Body.Close()
	if bad.StatusCode != http.StatusBadRequest {
		t.Fatalf("parallel cycle = %d, want 400", bad.StatusCode)
	}
}

func TestParallelDAGRespectsServerExecutionLimit(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	t.Chdir(t.TempDir())
	var active atomic.Int32
	var maxActive atomic.Int32
	var calls atomic.Int32
	release := make(chan struct{})
	started := make(chan struct{}, 2)
	s.runFn = func(context.Context, *run.LiveRegistry, *agentRegistry, string, string, string, string) (string, string, error) {
		current := active.Add(1)
		for previous := maxActive.Load(); current > previous && !maxActive.CompareAndSwap(previous, current); previous = maxActive.Load() {
		}
		calls.Add(1)
		started <- struct{}{}
		<-release
		active.Add(-1)
		return "", "ok", nil
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	response := make(chan *http.Response, 1)
	go func() {
		resp, err := postIdem(t, ts.URL+"/api/v1/parallel", `{"max":8,"tasks":[{"id":"a","prompt":"a"},{"id":"b","prompt":"b"}]}`)
		if err != nil {
			response <- nil
			return
		}
		response <- resp
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("first parallel task did not start")
	}
	select {
	case <-started:
		t.Fatal("second parallel task bypassed the server execution slot")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	resp := <-response
	if resp == nil {
		t.Fatal("parallel request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("parallel POST = %d, want 200", resp.StatusCode)
	}
	if calls.Load() != 2 || maxActive.Load() != 1 {
		t.Fatalf("calls=%d maxActive=%d, want 2 calls and max concurrency 1", calls.Load(), maxActive.Load())
	}
}

func TestIsolateRunnerEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	// POST dispatches (not 405) and rejects a missing command.
	resp, err := postIdem(t, ts.URL+"/api/v1/isolate", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("isolate POST = %d, want 400", resp.StatusCode)
	}
}

func TestVoiceSynthesizeEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("CREATECODE_VOICE_CMD", "echo {text}")
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := postIdem(t, ts.URL+"/api/v1/voice", `{"text":"hi there"}`)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("voice POST = %d, want 200", resp.StatusCode)
	}
	var got map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if out, _ := got["output"].(string); !strings.Contains(out, "hi there") {
		t.Fatalf("voice output = %+v", got)
	}
	// An out path that escapes the workspace is refused.
	esc, err := postIdem(t, ts.URL+"/api/v1/voice", `{"text":"x","out":"../escape.wav"}`)
	if err != nil {
		t.Fatal(err)
	}
	esc.Body.Close()
	if esc.StatusCode != http.StatusBadRequest {
		t.Fatalf("escaping out = %d, want 400", esc.StatusCode)
	}
}

func TestGithubRunsUsesRunner(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.gh = func(context.Context, string, string, ...string) ([]byte, error) {
		return []byte(`[{"databaseId":1,"workflowName":"ci","status":"completed","conclusion":"success"}]`), nil
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	got := getJSON(t, ts.URL+"/api/v1/github/runs?repo=o/r")
	if items, _ := got["items"].([]any); len(items) != 1 {
		t.Fatalf("github runs = %+v", got)
	}
}

func TestWorkflowWriteRunRequiresAdmin(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	t.Chdir(dir)
	if _, err := workflow.Save(dir, workflow.Workflow{Name: "x", Steps: []string{"echo hi"}}); err != nil {
		t.Fatal(err)
	}
	s.token = "root-token"
	if err := s.st.SeedAPIToken(context.Background(), "writer", "write", hashToken("write-token")); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	do := func(token, path, body string) int {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Idempotency-Key", token+"-"+path)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	// A write-scoped token may not save or run a workflow.
	if code := do("write-token", "/api/v1/workflows", `{"name":"x","steps":["echo hi"]}`); code != http.StatusForbidden {
		t.Fatalf("workflow save as writer = %d, want 403", code)
	}
	if code := do("write-token", "/api/v1/workflows/x/run", `{"confirm":true}`); code != http.StatusForbidden {
		t.Fatalf("workflow run as writer = %d, want 403", code)
	}
	// The admin token passes the gate and reaches body validation (400, not 403).
	if code := do("root-token", "/api/v1/workflows", `{}`); code != http.StatusBadRequest {
		t.Fatalf("workflow save as admin = %d, want 400", code)
	}
}
