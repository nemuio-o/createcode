package server

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/session"
)

// TestBackupAuthorizationBoundary covers backup creation, direct workspace
// reads, Git inspection, existing/renamed/symlinked artifacts, and the admin
// and full-local controls. SQLite database files are not supported text
// attachments; temporary-workspace attachment authorization is covered by the
// dedicated workspace authorization tests.
func TestBackupAuthorizationBoundary(t *testing.T) {
	const (
		serverToken = "synthetic-backup-server-token"
		ownerToken  = "synthetic-backup-owner-token"
		otherToken  = "synthetic-backup-other-token"
		readerToken = "synthetic-backup-reader-token"
		adminToken  = "synthetic-backup-admin-token"
	)
	dbPath := filepath.Join(t.TempDir(), "serve.db")
	t.Setenv("CREATECODE_DB", dbPath)
	s := newTestServerAt(t, dbPath, 2, time.Second)
	s.token = serverToken
	for _, fixture := range []struct {
		subject string
		token   string
		scopes  string
	}{
		{"owner", ownerToken, "read write"},
		{"other", otherToken, "read write"},
		{"reader", readerToken, "read"},
		{"backup-admin", adminToken, "read write admin"},
	} {
		if err := s.st.SeedAPIToken(t.Context(), fixture.subject, fixture.scopes, hashToken(fixture.token)); err != nil {
			t.Fatal(err)
		}
	}

	work := t.TempDir()
	t.Chdir(work)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	type response struct {
		status int
		body   []byte
	}
	request := func(method, path, token, body, key string) response {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, ts.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		return response{status: resp.StatusCode, body: data}
	}

	createTemporary := func(token, title, key string) session.Session {
		t.Helper()
		body := fmt.Sprintf(`{"title":%q,"model":"fixture","workspaceType":"temporary"}`, title)
		resp := request(http.MethodPost, "/api/v1/sessions", token, body, key)
		if resp.status != http.StatusCreated {
			t.Fatalf("temporary session creation = %d, want 201", resp.status)
		}
		var created struct {
			ID  string `json:"id"`
			CWD string `json:"cwd"`
		}
		if err := json.Unmarshal(resp.body, &created); err != nil {
			t.Fatal(err)
		}
		if created.ID == "" || created.CWD == "" {
			t.Fatal("temporary fixture identity is incomplete")
		}
		sess, err := s.st.GetSession(t.Context(), created.ID)
		if err != nil {
			t.Fatal(err)
		}
		return *sess
	}

	ownerTitle := "private-owner-title"
	otherTitle := "private-other-title"
	ownerMessage := "private-owner-message"
	otherMessage := "private-other-message"
	owner := createTemporary(ownerToken, ownerTitle, "backup-owner-session")
	other := createTemporary(otherToken, otherTitle, "backup-other-session")
	for _, fixture := range []struct {
		sess    session.Session
		title   string
		message string
	}{
		{owner, ownerTitle, ownerMessage},
		{other, otherTitle, otherMessage},
	} {
		if err := s.st.SetTitle(t.Context(), fixture.sess.ID, fixture.title); err != nil {
			t.Fatal(err)
		}
		if err := s.st.AppendMessages(t.Context(), fixture.sess.ID, []provider.Message{{Role: provider.RoleUser, Content: fixture.message}}); err != nil {
			t.Fatal(err)
		}
	}
	ownerMarker := []byte("owner-workspace-marker")
	otherMarker := []byte("other-workspace-marker")
	for _, fixture := range []struct {
		root   string
		marker []byte
	}{
		{owner.CWD, ownerMarker},
		{other.CWD, otherMarker},
	} {
		if err := os.WriteFile(filepath.Join(fixture.root, "workspace-marker.txt"), fixture.marker, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	temporaryOperations := func() string {
		t.Helper()
		rows, err := s.st.DB().QueryContext(t.Context(), `SELECT operation_hash,request_hash,session_id,owner_subject FROM temporary_session_operations ORDER BY operation_hash`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out strings.Builder
		for rows.Next() {
			var operationHash, requestHash, sessionID, ownerSubject string
			if err := rows.Scan(&operationHash, &requestHash, &sessionID, &ownerSubject); err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(&out, "%s|%s|%s|%s\n", operationHash, requestHash, sessionID, ownerSubject)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	baseline, err := s.st.ExportAll(t.Context(), 1000, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if baseline.Total != 2 || len(baseline.Items) != 2 {
		t.Fatalf("fixture sessions = %d/%d, want 2", baseline.Total, len(baseline.Items))
	}
	baselineOperations := temporaryOperations()

	fileExists := func(name string) bool {
		_, err := os.Stat(filepath.Join(work, name))
		return err == nil
	}
	contains := func(data []byte, markers ...string) bool {
		t.Helper()
		for _, marker := range markers {
			if !bytes.Contains(data, []byte(marker)) {
				return false
			}
		}
		return true
	}
	denyNoDisclosure := func(label string, resp response) {
		t.Helper()
		if resp.status != http.StatusForbidden {
			t.Fatalf("%s = %d, want 403", label, resp.status)
		}
		if contains(resp.body, owner.ID, ownerTitle, ownerMessage, other.ID, otherTitle, otherMessage) {
			t.Fatalf("%s disclosed temporary-session fixture data", label)
		}
	}
	templateDir := filepath.Join(work, ".createcode", "templates")
	if err := os.MkdirAll(templateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	templateBackup := filepath.Join(templateDir, "renamed-backup.md")
	if err := s.st.Backup(t.Context(), templateBackup); err != nil {
		t.Fatal(err)
	}
	templatePath := "/api/v1/templates/renamed-backup?cwd=" + url.QueryEscape(work)
	if resp := request(http.MethodGet, templatePath, otherToken, "", ""); resp.status != http.StatusForbidden || contains(resp.body, owner.ID, ownerTitle, other.ID, otherTitle) {
		t.Fatalf("non-admin template backup read = %d, want 403 without fixture data", resp.status)
	}
	if resp := request(http.MethodGet, templatePath, adminToken, "", ""); resp.status != http.StatusOK || !contains(resp.body, owner.ID, ownerTitle, other.ID, otherTitle) {
		t.Fatalf("admin template backup read = %d, want 200 with fixture data", resp.status)
	}

	// The owner can still use its own temporary workspace for ordinary files.
	ownerReadPath := "/api/v1/fs?path=workspace-marker.txt&cwd=" + url.QueryEscape(owner.CWD) + "&sessionID=" + url.QueryEscape(owner.ID)
	if resp := request(http.MethodGet, ownerReadPath, ownerToken, "", ""); resp.status != http.StatusOK || !bytes.Equal(resp.body, ownerMarker) {
		t.Fatalf("owner temporary workspace read = %d, want 200 with own marker", resp.status)
	}
	ownerRenderBody := fmt.Sprintf(`{"cwd":%q,"sessionID":%q,"paths":["workspace-marker.txt"],"prompt":"fixture"}`, owner.CWD, owner.ID)
	if resp := request(http.MethodPost, "/api/v1/attachments/render", ownerToken, ownerRenderBody, ""); resp.status != http.StatusOK || !contains(resp.body, string(ownerMarker)) {
		t.Fatalf("owner temporary workspace attachment render = %d, want own marker", resp.status)
	}

	for _, tc := range []struct {
		label string
		token string
		dest  string
		key   string
	}{
		{"unauthenticated", "", "unauthenticated-backup.db", "backup-unauth"},
		{"read-only", readerToken, "reader-backup.db", "backup-reader"},
		{"owner", ownerToken, "owner-backup.db", "backup-owner"},
		{"other", otherToken, "other-backup.db", "backup-other"},
	} {
		resp := request(http.MethodPost, "/api/v1/backup", tc.token, fmt.Sprintf(`{"dest":%q}`, tc.dest), tc.key)
		want := http.StatusForbidden
		if tc.token == "" {
			want = http.StatusUnauthorized
		}
		if resp.status != want {
			t.Fatalf("%s backup creation = %d, want %d", tc.label, resp.status, want)
		}
		if fileExists(tc.dest) {
			t.Fatalf("%s backup creation created %s", tc.label, tc.dest)
		}
		if contains(resp.body, owner.ID, ownerTitle, ownerMessage, other.ID, otherTitle, otherMessage) {
			t.Fatalf("%s backup denial disclosed fixture data", tc.label)
		}
	}
	migrateBackup := dbPath + ".pre-apply.bak"
	migrateResponse := request(http.MethodPost, "/api/v1/migrate/apply", ownerToken, `{"confirm":true}`, "backup-owner-migrate")
	if migrateResponse.status != http.StatusForbidden {
		t.Fatalf("non-admin migration backup = %d, want 403", migrateResponse.status)
	}
	if _, err := os.Stat(migrateBackup); !os.IsNotExist(err) {
		t.Fatalf("non-admin migration created backup: stat err = %v", err)
	}
	adminMigration := request(http.MethodPost, "/api/v1/migrate/apply", adminToken, `{"confirm":true}`, "backup-admin-migrate")
	if adminMigration.status != http.StatusOK {
		t.Fatalf("admin migration apply = %d, want 200: %s", adminMigration.status, adminMigration.body)
	}
	if err := session.VerifySQLite(migrateBackup); err != nil {
		t.Fatalf("admin migration backup is invalid: %v", err)
	}

	adminBackup := "admin-full.db"
	createBackup := func(token, dest, key string) []byte {
		t.Helper()
		resp := request(http.MethodPost, "/api/v1/backup", token, fmt.Sprintf(`{"dest":%q}`, dest), key)
		if resp.status != http.StatusCreated {
			t.Fatalf("backup %s = %d, want 201", dest, resp.status)
		}
		var result struct {
			Dest string `json:"dest"`
			Path string `json:"path"`
		}
		if err := json.Unmarshal(resp.body, &result); err != nil {
			t.Fatal(err)
		}
		if result.Dest != dest || result.Path == "" {
			t.Fatalf("backup response did not identify %s", dest)
		}
		path := filepath.Join(work, dest)
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("backup file %s missing", dest)
		}
		if err := session.VerifySQLite(path); err != nil {
			t.Fatalf("backup file %s invalid: %v", dest, err)
		}
		return mustReadFile(t, path)
	}
	readBackup := func(token, dest string) response {
		t.Helper()
		return request(http.MethodGet, "/api/v1/fs?path="+url.QueryEscape(dest), token, "", "")
	}
	adminBytes := createBackup(adminToken, adminBackup, "backup-admin")
	adminRead := readBackup(adminToken, adminBackup)
	if adminRead.status != http.StatusOK {
		t.Fatalf("admin workspace read = %d, want 200", adminRead.status)
	}
	if !bytes.Equal(adminRead.body, adminBytes) {
		t.Fatal("admin workspace read did not return the backup bytes")
	}
	if !contains(adminRead.body, owner.ID, ownerTitle, ownerMessage, other.ID, otherTitle, otherMessage) {
		t.Fatal("admin backup is missing fixture data")
	}

	if out, failed := runGit(work, "init"); failed {
		t.Fatalf("git init: %s", out)
	}
	for _, args := range [][]string{
		{"config", "user.email", "backup-test@example.invalid"},
		{"config", "user.name", "Backup test"},
		{"add", adminBackup},
		{"commit", "-m", "backup fixture"},
	} {
		if out, failed := runGit(work, args...); failed {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	gitShowPath := "/api/v1/git/show?revision=HEAD&path=" + url.QueryEscape(adminBackup)

	renderBody := func(path string) string {
		return fmt.Sprintf(`{"paths":[%q],"prompt":"fixture"}`, path)
	}
	for _, tc := range []struct {
		label string
		token string
	}{
		{"owner", ownerToken},
		{"other", otherToken},
		{"reader", readerToken},
	} {
		denyNoDisclosure(tc.label+" direct read", readBackup(tc.token, adminBackup))
		denyNoDisclosure(tc.label+" git show", request(http.MethodGet, gitShowPath, tc.token, "", ""))
	}
	denyNoDisclosure("dot-path alias direct read", readBackup(otherToken, "./"+adminBackup))
	if resp := request(http.MethodGet, gitShowPath, adminToken, "", ""); resp.status != http.StatusOK || !contains(resp.body, owner.ID, ownerTitle, other.ID, otherTitle) {
		t.Fatalf("admin git show = %d, body lacks fixture data", resp.status)
	}

	beforeReplay := mustReadFile(t, filepath.Join(work, adminBackup))
	denyNoDisclosure("non-admin idempotent backup replay", request(http.MethodPost, "/api/v1/backup", otherToken, fmt.Sprintf(`{"dest":%q}`, adminBackup), "backup-admin"))
	if afterReplay := mustReadFile(t, filepath.Join(work, adminBackup)); !bytes.Equal(beforeReplay, afterReplay) {
		t.Fatal("non-admin backup replay changed the existing backup")
	}

	existingBackup := "preexisting-alternate.data"
	if err := s.st.Backup(t.Context(), filepath.Join(work, existingBackup)); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(work, "nested")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	renamedBackup := filepath.Join("nested", "renamed-copy.txt")
	if err := os.WriteFile(filepath.Join(work, renamedBackup), adminBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, artifact := range []string{existingBackup, renamedBackup} {
		denyNoDisclosure(artifact+" direct read", readBackup(otherToken, artifact))
		if resp := readBackup(adminToken, artifact); resp.status != http.StatusOK || !bytes.Equal(resp.body, mustReadFile(t, filepath.Join(work, artifact))) {
			t.Fatalf("admin could not read existing artifact %s", artifact)
		}
	}
	symlinkAlias := filepath.Join(work, "backup-alias.txt")
	symlinkTested := false
	if err := os.Symlink(filepath.Join(work, adminBackup), symlinkAlias); err == nil {
		symlinkTested = true
		aliasRead := readBackup(otherToken, "backup-alias.txt")
		if aliasRead.status != http.StatusForbidden && aliasRead.status != http.StatusNotFound {
			t.Fatalf("symlink alias direct read = %d, want 403 or hidden 404", aliasRead.status)
		}
		if contains(aliasRead.body, owner.ID, ownerTitle, ownerMessage, other.ID, otherTitle, otherMessage) {
			t.Fatal("symlink alias direct read disclosed temporary-session fixture data")
		}
	} else {
		t.Logf("symlink control skipped: %v", err)
	}

	ordinaryText := "ordinary-project.txt"
	if err := os.WriteFile(filepath.Join(work, ordinaryText), []byte("ordinary project content"), 0o600); err != nil {
		t.Fatal(err)
	}
	ordinaryDB := "ordinary-project.db"
	projectDB, err := sql.Open("sqlite", filepath.Join(work, ordinaryDB))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := projectDB.Exec(`CREATE TABLE sessions(id TEXT); CREATE TABLE messages(body TEXT); INSERT INTO messages(body) VALUES('ordinary');`); err != nil {
		projectDB.Close()
		t.Fatal(err)
	}
	if err := projectDB.Close(); err != nil {
		t.Fatal(err)
	}
	for _, ordinary := range []string{ordinaryText, ordinaryDB} {
		resp := readBackup(otherToken, ordinary)
		if resp.status != http.StatusOK {
			t.Fatalf("ordinary project file %s read = %d, want 200", ordinary, resp.status)
		}
		if ordinary != ordinaryText {
			continue // SQLite files are not supported text attachments.
		}
		rendered := request(http.MethodPost, "/api/v1/attachments/render", otherToken, renderBody(ordinary), "")
		if rendered.status != http.StatusOK || !contains(rendered.body, "ordinary") {
			t.Fatalf("ordinary project file %s attachment render = %d", ordinary, rendered.status)
		}
	}

	// Full-local direct access remains available without the API.
	localPath := filepath.Join(work, adminBackup)
	if err := session.VerifySQLite(localPath); err != nil {
		t.Fatalf("local backup invalid: %v", err)
	}
	localDB, err := sql.Open("sqlite", "file:"+filepath.ToSlash(localPath)+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer localDB.Close()
	var localTitle string
	if err := localDB.QueryRowContext(t.Context(), `SELECT title FROM sessions WHERE id=?`, owner.ID).Scan(&localTitle); err != nil || localTitle != ownerTitle {
		t.Fatalf("local backup query = %q, err = %v", localTitle, err)
	}

	// The tokenless open server is the trusted full-local HTTP mode.
	s.token = ""
	if resp := readBackup("", adminBackup); resp.status != http.StatusOK || !bytes.Equal(resp.body, adminBytes) {
		t.Fatalf("tokenless local backup read = %d, want 200 with backup bytes", resp.status)
	}
	if resp := request(http.MethodPost, "/api/v1/attachments/render", "", renderBody(adminBackup), ""); resp.status != http.StatusBadRequest || contains(resp.body, owner.ID, ownerTitle, other.ID, otherTitle) {
		t.Fatalf("tokenless local binary attachment = %d, want 400 without fixture data", resp.status)
	}
	localHTTPBackup := "local-http-backup.db"
	if resp := request(http.MethodPost, "/api/v1/backup", "", fmt.Sprintf(`{"dest":%q}`, localHTTPBackup), "backup-local-http"); resp.status != http.StatusCreated {
		t.Fatalf("tokenless local backup creation = %d, want 201", resp.status)
	}
	if resp := request(http.MethodGet, gitShowPath, "", "", ""); resp.status != http.StatusOK || !contains(resp.body, owner.ID, ownerTitle, other.ID, otherTitle) {
		t.Fatalf("tokenless local git show = %d, want 200 with backup data", resp.status)
	}
	if err := session.VerifySQLite(filepath.Join(work, localHTTPBackup)); err != nil {
		t.Fatalf("tokenless local backup invalid: %v", err)
	}

	// Failed authorization probes must not mutate source fixtures.
	after, err := s.st.ExportAll(t.Context(), 1000, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(baseline, after) {
		t.Fatal("backup/read probes changed the source fixture export")
	}
	if got := temporaryOperations(); got != baselineOperations {
		t.Fatal("backup/read probes changed the source temporary-session ownership rows")
	}
	for _, fixture := range []struct {
		root   string
		marker []byte
	}{
		{owner.CWD, ownerMarker},
		{other.CWD, otherMarker},
	} {
		got, err := os.ReadFile(filepath.Join(fixture.root, "workspace-marker.txt"))
		if err != nil || !bytes.Equal(got, fixture.marker) {
			t.Fatal("temporary workspace marker changed")
		}
	}

	if symlinkTested {
		t.Log("authorization boundary passed: non-admin backup/migration creation and fs/render/git-show/template reads denied, existing/renamed/symlinked artifacts denied, admin/local controls preserved")
	} else {
		t.Log("authorization boundary passed: non-admin backup/migration creation and fs/render/git-show/template reads denied, existing/renamed artifacts denied, admin/local controls preserved; symlink case skipped by platform privilege")
	}
}

func TestDatabaseBackupGitDiffAuthorization(t *testing.T) {
	const (
		serverToken = "synthetic-diff-server-token"
		readerToken = "synthetic-diff-reader-token"
		adminToken  = "synthetic-diff-admin-token"
	)
	dbPath := filepath.Join(t.TempDir(), "serve.db")
	t.Setenv("CREATECODE_DB", dbPath)
	s := newTestServerAt(t, dbPath, 2, time.Second)
	s.token = serverToken
	for _, fixture := range []struct {
		subject string
		token   string
		scopes  string
	}{
		{"reader", readerToken, "read"},
		{"backup-admin", adminToken, "read write admin"},
	} {
		if err := s.st.SeedAPIToken(t.Context(), fixture.subject, fixture.scopes, hashToken(fixture.token)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.st.CreateSession(t.Context(), "first private title", "/private", "model"); err != nil {
		t.Fatal(err)
	}
	firstPath := filepath.Join(t.TempDir(), "first.db")
	if err := s.st.Backup(t.Context(), firstPath); err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(firstPath)
	if err != nil {
		t.Fatal(err)
	}

	repo := t.TempDir()
	if out, failed := runGit(repo, "init"); failed {
		t.Fatalf("git init: %s", out)
	}
	for _, args := range [][]string{{"config", "user.email", "backup-test@example.invalid"}, {"config", "user.name", "Backup test"}} {
		if out, failed := runGit(repo, args...); failed {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	artifact := filepath.Join(repo, "private-artifact")
	if err := os.WriteFile(filepath.Join(repo, ".gitattributes"), []byte("private-artifact diff\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(artifact, []byte("placeholder\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "."}, {"commit", "-m", "baseline"}} {
		if out, failed := runGit(repo, args...); failed {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	if err := os.WriteFile(artifact, first, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "private-artifact"}, {"commit", "-m", "add backup"}} {
		if out, failed := runGit(repo, args...); failed {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	if _, err := s.st.CreateSession(t.Context(), "second private title", "/private", "model"); err != nil {
		t.Fatal(err)
	}
	secondPath := filepath.Join(t.TempDir(), "second.db")
	if err := s.st.Backup(t.Context(), secondPath); err != nil {
		t.Fatal(err)
	}
	second, err := os.ReadFile(secondPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(artifact, second, 0o600); err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	request := func(path, token string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, body
	}
	query := "?cwd=" + url.QueryEscape(repo)
	for _, endpoint := range []string{"/api/v1/diff" + query, "/api/v1/git/show?cwd=" + url.QueryEscape(repo) + "&revision=HEAD"} {
		status, body := request(endpoint, readerToken)
		if status != http.StatusForbidden {
			t.Fatalf("non-admin %s = %d, want 403; leaked marker=%t", endpoint, status, bytes.Contains(body, []byte("first private title")))
		}
		if bytes.Contains(body, []byte("first private title")) {
			t.Fatalf("non-admin %s disclosed backup content", endpoint)
		}
		if status, _ := request(endpoint, adminToken); status != http.StatusOK {
			t.Fatalf("admin %s = %d, want 200", endpoint, status)
		}
	}
	for _, endpoint := range []string{"/api/v1/github/pr/diff?number=1", "/api/v1/github/pr/review-prompt?number=1"} {
		if status, _ := request(endpoint, readerToken); status != http.StatusForbidden {
			t.Fatalf("non-admin %s = %d, want 403", endpoint, status)
		}
	}

	ordinaryRepo := t.TempDir()
	if out, failed := runGit(ordinaryRepo, "init"); failed {
		t.Fatalf("ordinary git init: %s", out)
	}
	for _, args := range [][]string{{"config", "user.email", "backup-test@example.invalid"}, {"config", "user.name", "Backup test"}} {
		if out, failed := runGit(ordinaryRepo, args...); failed {
			t.Fatalf("ordinary git %v: %s", args, out)
		}
	}
	ordinaryPath := filepath.Join(ordinaryRepo, "notes.txt")
	if err := os.WriteFile(ordinaryPath, []byte("before\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "."}, {"commit", "-m", "ordinary baseline"}} {
		if out, failed := runGit(ordinaryRepo, args...); failed {
			t.Fatalf("ordinary git %v: %s", args, out)
		}
	}
	if err := os.WriteFile(ordinaryPath, []byte("after\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if status, _ := request("/api/v1/diff?cwd="+url.QueryEscape(ordinaryRepo), readerToken); status != http.StatusOK {
		t.Fatalf("ordinary non-admin diff = %d, want 200", status)
	}
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
