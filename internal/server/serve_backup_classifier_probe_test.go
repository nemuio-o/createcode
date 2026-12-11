package server

import (
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/session"
)

// Case-only column changes, added columns and a missing operation table must remain
// classified. Inspection errors must deny non-admin reads. These focused probes
// do not establish boundary closure. No listener is used.
func TestBackupClassifierFailureProbes(t *testing.T) {
	ctx := context.Background()
	st, err := session.Open(filepath.Join(t.TempDir(), "source.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	const marker = "synthetic-foreign-session-message-classifier-probe"
	foreign, err := st.CreateTemporarySession(ctx, "synthetic-operation", "synthetic-request", t.TempDir(), "synthetic foreign title", "synthetic-model", "synthetic-owner")
	if err != nil {
		t.Fatal(err)
	}
	id := foreign.ID
	if err := st.AppendMessages(ctx, id, []provider.Message{{Role: provider.RoleUser, Content: marker}}); err != nil {
		t.Fatal(err)
	}
	before, err := st.Export(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	s := &server{st: st}
	// Preserve access to an unrelated project database, even with overlapping
	// table names. This control uses no listener or real workspace data.
	t.Run("unrelated_sqlite", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "project.db")
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.Exec(`CREATE TABLE sessions(ID TEXT); CREATE TABLE messages(body TEXT); INSERT INTO messages VALUES('synthetic ordinary content')`)
		closeErr := db.Close()
		if err != nil || closeErr != nil {
			t.Fatalf("fixture creation: %v; close: %v", err, closeErr)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if session.IsDatabaseBackupContent(ctx, data) {
			t.Fatal("unrelated SQLite must not be classified")
		}
		if got := session.ClassifyDatabaseBackupContent(ctx, data); got != session.DatabaseBackupUnrelated {
			t.Fatalf("unrelated SQLite classification=%v", got)
		}
		r := httptest.NewRequest(http.MethodGet, "/api/v1/fs?cwd="+url.QueryEscape(filepath.Dir(path))+"&path=project.db", nil)
		r = r.WithContext(context.WithValue(ctx, authCtxKey{}, authInfo{subject: "synthetic-other", scopes: map[string]bool{"read": true}}))
		guard := httptest.NewRecorder()
		if !s.authorizeBackupRead(guard, r, data) {
			t.Fatal("unrelated SQLite guard denied read")
		}
		response := httptest.NewRecorder()
		s.handleFS(response, r)
		if response.Code != http.StatusOK || !bytes.Equal(response.Body.Bytes(), data) {
			t.Fatal("unrelated SQLite must remain readable with exact bytes")
		}
	})
	for _, tc := range []struct {
		name, mutation string
		corrupt        bool
		wantClassified bool
	}{
		{"added_column", `ALTER TABLE sessions ADD COLUMN probe_extra TEXT`, false, true},
		{"uppercase_column", `ALTER TABLE sessions RENAME COLUMN title TO TITLE`, false, true},
		{"missing_operation_table", `DROP TABLE temporary_session_operations`, false, true},
		{"invalid_view", `PRAGMA writable_schema=ON; INSERT INTO sqlite_schema(type,name,tbl_name,rootpage,sql) VALUES('view','probe_bad','probe_bad',0,'CREATE VIEW probe_bad AS SELECT FROM'); PRAGMA writable_schema=OFF`, false, false},
		{"invalid_page_size", "", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "artifact.data")
			if err := st.Backup(ctx, path); err != nil {
				t.Fatal(err)
			}
			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			if tc.mutation != "" {
				if _, err := db.Exec(tc.mutation); err != nil {
					db.Close()
					t.Fatal(err)
				}
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if tc.corrupt {
				data[16], data[17] = 0, 3
			}
			if !bytes.Contains(data, []byte(marker)) {
				t.Fatal("fixture lost synthetic message")
			}
			if got := session.IsDatabaseBackupContent(ctx, data); got != tc.wantClassified {
				t.Fatalf("classified = %t, want %t", got, tc.wantClassified)
			}
			want := session.DatabaseBackupRecognized
			if !tc.wantClassified {
				want = session.DatabaseBackupIndeterminate
			}
			if got := session.ClassifyDatabaseBackupContent(ctx, data); got != want {
				t.Fatalf("classification=%v, want %v", got, want)
			}
			// Independently identify Deserialize versus schema-query failure.
			inspect, err := sql.Open("sqlite", ":memory:")
			if err != nil {
				t.Fatal(err)
			}
			defer inspect.Close()
			conn, err := inspect.Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			deserializeErr := conn.Raw(func(raw any) error { return raw.(interface{ Deserialize([]byte) error }).Deserialize(data) })
			var title, message string
			queryErr := deserializeErr
			if queryErr == nil {
				queryErr = conn.QueryRowContext(ctx, `SELECT s.title,m.content FROM sessions s JOIN messages m ON m.session_id=s.id WHERE s.id=?`, id).Scan(&title, &message)
			}
			if tc.name == "invalid_view" || tc.corrupt {
				if queryErr == nil {
					t.Fatal("expected inspection error")
				}
			} else if queryErr != nil || message != marker || title != "synthetic foreign title" {
				t.Fatalf("retained rows: title=%q message=%q err=%v", title, message, queryErr)
			}
			t.Logf("deserialize error=%v; retained-row query error=%v", deserializeErr, queryErr)
			r := httptest.NewRequest(http.MethodGet, "/api/v1/fs", nil)
			r = r.WithContext(context.WithValue(ctx, authCtxKey{}, authInfo{subject: "synthetic-other", scopes: map[string]bool{"read": true}}))
			w := httptest.NewRecorder()
			allowed := s.authorizeBackupRead(w, r, data)
			if allowed {
				t.Fatalf("allowed=%t classified=%t", allowed, tc.wantClassified)
			}
			if w.Code != http.StatusForbidden || bytes.Contains(w.Body.Bytes(), []byte(marker)) || bytes.Contains(w.Body.Bytes(), []byte("SQLite format 3\x00")) {
				t.Fatal("denial must be 403 without marker")
			}
			t.Logf("non-admin guard allowed=%t; synthetic marker retained in bytes", allowed)
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
			r.URL.RawQuery = "cwd=" + url.QueryEscape(filepath.Dir(path)) + "&path=artifact.data"
			response := httptest.NewRecorder()
			s.handleFS(response, r)
			if response.Code != http.StatusForbidden || bytes.Contains(response.Body.Bytes(), []byte(marker)) || bytes.Contains(response.Body.Bytes(), []byte("SQLite format 3\x00")) {
				t.Fatal("filesystem denial must be 403 without marker")
			}
			t.Logf("filesystem handler status=%d", response.Code)
			{
				for _, actor := range []struct {
					name  string
					info  authInfo
					allow bool
				}{
					{"owner", authInfo{subject: "synthetic-owner", scopes: map[string]bool{"read": true}}, false},
					{"admin", authInfo{subject: "synthetic-admin", scopes: map[string]bool{"read": true, "admin": true}}, true},
				} {
					t.Run(actor.name, func(t *testing.T) {
						request := r.WithContext(context.WithValue(ctx, authCtxKey{}, actor.info))
						guard := httptest.NewRecorder()
						if got := s.authorizeBackupRead(guard, request, data); got != actor.allow {
							t.Fatalf("guard allowed=%t, want %t", got, actor.allow)
						}
						response := httptest.NewRecorder()
						s.handleFS(response, request)
						if actor.allow {
							if response.Code != http.StatusOK || !bytes.Equal(response.Body.Bytes(), data) {
								t.Fatal("admin must receive exact backup bytes")
							}
						} else if guard.Code != http.StatusForbidden || response.Code != http.StatusForbidden ||
							bytes.Contains(guard.Body.Bytes(), []byte(marker)) || bytes.Contains(response.Body.Bytes(), []byte(marker)) ||
							bytes.Contains(response.Body.Bytes(), []byte("SQLite format 3\x00")) {
							t.Fatal("non-admin owner must receive 403 without fixture bytes")
						}
					})
				}
			}
		})
	}
	after, err := st.Export(ctx, id)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("source export changed: %v", err)
	}
	owner, err := st.TemporaryWorkspaceSubject(ctx, id)
	if err != nil || owner != "synthetic-owner" {
		t.Fatalf("source owner=%q err=%v", owner, err)
	}
}
