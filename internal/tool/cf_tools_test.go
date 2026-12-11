package tool

import (
	"context"
	"strings"
	"testing"
)

// failExec is a wrangler fake that fails the test if it is reached, so argument
// validation can be checked without running the CLI.
func failExec(t *testing.T) wranglerExec {
	t.Helper()
	return func(context.Context, string, []string) (string, string, error) {
		t.Fatal("wrangler must not run")
		return "", "", nil
	}
}

func TestD1ReadOnlyValidation(t *testing.T) {
	allowed := []string{
		"SELECT * FROM users",
		"select count(*) from t",
		"WITH x AS (SELECT 1) SELECT * FROM x",
		"PRAGMA table_info(users)",
		"EXPLAIN SELECT * FROM users",
		"SELECT REPLACE(name, 'a', 'b') FROM t",
		"SELECT CASE WHEN a THEN 1 ELSE 0 END FROM t",
	}
	for _, sql := range allowed {
		if err := validateReadOnlySQL(sql); err != nil {
			t.Errorf("read-only %q should pass: %v", sql, err)
		}
	}

	refused := []string{
		"INSERT INTO t VALUES (1)",
		"UPDATE t SET a = 1",
		"DELETE FROM t",
		"CREATE TABLE t (a int)",
		"DROP TABLE t",
		"SELECT 1; DROP TABLE t",
		"SELECT 1 -- comment",
		"SELECT 1 /* c */",
		"WITH x AS (DELETE FROM t RETURNING *) SELECT * FROM x",
	}
	for _, sql := range refused {
		if err := validateReadOnlySQL(sql); err == nil {
			t.Errorf("write/unsafe %q should be refused", sql)
		}
	}
}

func TestD1WriteRequiresSingleStatement(t *testing.T) {
	if err := validateSingleStatement("INSERT INTO t VALUES (1)"); err != nil {
		t.Fatalf("a single writing statement should pass with write:true: %v", err)
	}
	if err := validateSingleStatement("INSERT INTO t VALUES (1); DROP TABLE t"); err == nil {
		t.Fatal("multiple statements should still be refused")
	}
}

func TestD1QueryArgumentValidation(t *testing.T) {
	tool := D1QueryTool{Exec: failExec(t)}

	if _, err := tool.Run(context.Background(), mustJSON(t, map[string]any{"database": "", "sql": "SELECT 1"})); err == nil || !strings.Contains(err.Error(), "database is required") {
		t.Fatalf("empty database err = %v", err)
	}
	if _, err := tool.Run(context.Background(), mustJSON(t, map[string]any{"database": "-x", "sql": "SELECT 1"})); err == nil || !strings.Contains(err.Error(), "not a flag") {
		t.Fatalf("flag database err = %v", err)
	}
	if _, err := tool.Run(context.Background(), mustJSON(t, map[string]any{"database": "db", "sql": "INSERT INTO t VALUES (1)"})); err == nil || !strings.Contains(err.Error(), "write:true") {
		t.Fatalf("write without write:true err = %v", err)
	}
}

func TestD1QueryRunsReadOnlyAndScrubsSecrets(t *testing.T) {
	const secret = "ghp_abcdefghijklmnopqrstuvwxyz0123456789"
	var gotArgs []string
	tool := D1QueryTool{Exec: func(_ context.Context, _ string, args []string) (string, string, error) {
		gotArgs = args
		return `[{"results":[{"name":"` + secret + `"}],"success":true}]`, "", nil
	}}
	r, err := tool.Run(context.Background(), mustJSON(t, map[string]any{"database": "db", "sql": "SELECT name FROM t"}))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"d1", "execute", "db", "--command", "SELECT name FROM t", "--json"}
	if strings.Join(gotArgs, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("args = %v, want %v", gotArgs, want)
	}
	if strings.Contains(r.Output, secret) {
		t.Fatalf("output must not contain the secret: %q", r.Output)
	}
	if !strings.Contains(r.Output, "name") {
		t.Fatalf("output should still show the row: %q", r.Output)
	}
}

func TestD1QueryAllowsWriteWithFlag(t *testing.T) {
	tool := D1QueryTool{Exec: func(context.Context, string, []string) (string, string, error) {
		return `[{"results":[],"success":true}]`, "", nil
	}}
	if _, err := tool.Run(context.Background(), mustJSON(t, map[string]any{
		"database": "db", "sql": "INSERT INTO t VALUES (1)", "write": true,
	})); err != nil {
		t.Fatalf("write:true should allow a single writing statement: %v", err)
	}
}

func TestCFLogsArgumentValidation(t *testing.T) {
	tool := CFLogsTool{Exec: failExec(t)}
	if _, err := tool.Run(context.Background(), mustJSON(t, map[string]any{"worker": "-x"})); err == nil || !strings.Contains(err.Error(), "not a flag") {
		t.Fatalf("flag worker err = %v", err)
	}
}

func TestCFLogsTailAndFilters(t *testing.T) {
	var gotArgs []string
	fixture := strings.Join([]string{
		`{"outcome":"ok","eventTimestamp":1761991200000,"event":{"request":{"url":"https://x/a","method":"GET"},"response":{"status":200}},"logs":[{"message":["hello"],"level":"log"}]}`,
		`{"outcome":"exception","event":{"request":{"url":"https://x/b","method":"POST"},"response":{"status":500}},"exceptions":[{"name":"Error","message":"boom"}]}`,
	}, "\n")
	tool := CFLogsTool{Exec: func(_ context.Context, _ string, args []string) (string, string, error) {
		gotArgs = args
		return fixture, "", nil
	}}
	r, err := tool.Run(context.Background(), mustJSON(t, map[string]any{"worker": "my-worker", "seconds": 2, "status": "exception"}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(gotArgs, "\x00") != "tail\x00my-worker\x00--format\x00json" {
		t.Fatalf("args = %v", gotArgs)
	}
	if strings.Contains(r.Output, "hello") {
		t.Fatalf("status filter should drop the ok line: %q", r.Output)
	}
	if !strings.Contains(r.Output, "boom") {
		t.Fatalf("output should include the exception: %q", r.Output)
	}
}

func TestWranglerToolsRequireApproval(t *testing.T) {
	if !(CFLogsTool{}).RequiresApproval() {
		t.Fatal("cf_logs must require approval")
	}
	if !(D1QueryTool{}).RequiresApproval() {
		t.Fatal("d1_query must require approval")
	}
}

func TestClampSecondsAndLimit(t *testing.T) {
	if got := clampSeconds(0); got != cfLogsDefaultSeconds {
		t.Fatalf("clampSeconds(0) = %d", got)
	}
	if got := clampSeconds(9999); got != cfLogsMaxSeconds {
		t.Fatalf("clampSeconds(9999) = %d", got)
	}
	if got := clampLimit(9999, d1DefaultRowLimit, d1MaxRowLimit); got != d1MaxRowLimit {
		t.Fatalf("clampLimit = %d", got)
	}
}
