package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// D1QueryTool runs one statement against a D1 database with
// `wrangler d1 execute <db> --command <sql> --json`. Reads are the default and
// the only thing allowed without write:true; every call needs approval.
type D1QueryTool struct {
	WS   *Workspace
	Exec wranglerExec // nil runs the real wrangler; tests use a fake
}

func (D1QueryTool) Name() string { return "d1_query" }
func (D1QueryTool) Description() string {
	return "Run ONE statement against a D1 database via `wrangler d1 execute <db> --command <sql> --json`. Without write:true only SELECT, WITH ... SELECT, PRAGMA, or EXPLAIN are allowed. Multiple statements and comments are refused. Rows are capped by limit. Needs approval."
}
func (D1QueryTool) RequiresApproval() bool { return true }
func (D1QueryTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"database":{"type":"string","description":"D1 database name or binding"},"sql":{"type":"string","description":"A single statement; read-only unless write is true"},"write":{"type":"boolean","description":"Allow a writing statement (still needs approval)"},"limit":{"type":"integer","description":"Maximum rows to return (default 100, max 500)"}},"required":["database","sql"]}`)
}

func (t D1QueryTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Database string `json:"database"`
		SQL      string `json:"sql"`
		Write    bool   `json:"write"`
		Limit    int    `json:"limit"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return Result{}, err
		}
	}
	db := strings.TrimSpace(a.Database)
	if db == "" {
		return Result{}, fmt.Errorf("database is required")
	}
	if leadingFlag(db) {
		return Result{}, fmt.Errorf("database must be a name, not a flag: %q", db)
	}
	sql := strings.TrimSpace(a.SQL)
	if a.Write {
		if err := validateSingleStatement(sql); err != nil {
			return Result{}, err
		}
	} else if err := validateReadOnlySQL(sql); err != nil {
		return Result{}, err
	}
	if err := requireWrangler(t.Exec); err != nil {
		return Result{}, err
	}
	limit := clampLimit(a.Limit, d1DefaultRowLimit, d1MaxRowLimit)

	run := t.Exec
	if run == nil {
		run = runWrangler
	}
	dir := ""
	if t.WS != nil {
		dir = t.WS.Root
	}
	runCtx, cancel := context.WithTimeout(ctx, d1RunTimeout)
	defer cancel()
	stdout, stderr, err := run(runCtx, dir, d1Args(db, sql))
	if err != nil && strings.TrimSpace(stdout) == "" {
		return Result{}, fmt.Errorf("wrangler d1 execute failed: %v: %s", err, scrubSecrets(strings.TrimSpace(stderr)))
	}

	rows, perr := parseD1Rows(stdout)
	if perr != nil {
		out := strings.TrimSpace(stdout + "\n" + stderr)
		return Result{Title: "d1_query " + db, Output: scrubSecrets(out), IsError: true}, nil
	}
	shown := rows
	truncated := false
	if len(shown) > limit {
		shown = shown[:limit]
		truncated = true
	}
	out := renderD1Rows(shown)
	if truncated {
		out += fmt.Sprintf("\n... (%d rows total, kept the first %d; raise limit to see more, max %d)", len(rows), limit, d1MaxRowLimit)
	}
	if strings.TrimSpace(out) == "" {
		out = "no rows"
	}
	return Result{
		Title:  "d1_query " + db,
		Output: scrubSecrets(out),
		Metadata: map[string]any{
			"database": db, "rows": len(shown), "total": len(rows), "limit": limit,
		},
	}, nil
}

// --- read-only SQL guard -------------------------------------------------

// sqlToken is one word of a statement, with its parenthesis depth and whether a
// "(" follows it (so REPLACE(...) reads as a function, not a statement verb).
type sqlToken struct {
	word  string
	depth int
	call  bool
}

// writeVerbs are statement keywords that write or change state. They are refused
// at the top level of a read-only statement and when not a function call, so a
// CASE ... END or REPLACE(...) inside a SELECT still passes.
var writeVerbs = map[string]bool{
	"INSERT": true, "UPDATE": true, "DELETE": true, "REPLACE": true,
	"CREATE": true, "DROP": true, "ALTER": true, "TRUNCATE": true,
	"ATTACH": true, "DETACH": true, "VACUUM": true, "PRAGMA": true,
	"REINDEX": true, "ANALYZE": true, "BEGIN": true, "COMMIT": true,
	"ROLLBACK": true, "SAVEPOINT": true, "RELEASE": true, "UPSERT": true,
	"INTO": true,
}

// scanSQL tokenizes a statement. String literals and quoted identifiers are
// skipped, any comment is refused, and a second statement is refused.
func scanSQL(s string) ([]sqlToken, error) {
	var toks []sqlToken
	var cur strings.Builder
	depth := 0
	lastWord := -1
	flush := func() {
		if cur.Len() > 0 {
			toks = append(toks, sqlToken{word: strings.ToUpper(cur.String()), depth: depth})
			lastWord = len(toks) - 1
			cur.Reset()
		}
	}
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\f' || c == '\v':
			flush()
			i++
		case c == '-' && i+1 < len(s) && s[i+1] == '-':
			return nil, errors.New("comments are not allowed")
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			return nil, errors.New("comments are not allowed")
		case c == '\'' || c == '"' || c == '`':
			flush()
			lastWord = -1
			next, err := skipQuoted(s, i, c)
			if err != nil {
				return nil, err
			}
			i = next
		case c == '[':
			flush()
			lastWord = -1
			next, err := skipBracket(s, i)
			if err != nil {
				return nil, err
			}
			i = next
		case c == ';':
			flush()
			lastWord = -1
			if strings.TrimSpace(s[i+1:]) != "" {
				return nil, errors.New("only one statement is allowed")
			}
			i++
		case c == '(':
			flush()
			if lastWord >= 0 {
				toks[lastWord].call = true
			}
			lastWord = -1
			depth++
			i++
		case c == ')':
			flush()
			lastWord = -1
			if depth > 0 {
				depth--
			}
			i++
		case sqlWordChar(c):
			cur.WriteByte(c)
			i++
		default:
			flush()
			lastWord = -1
			i++
		}
	}
	flush()
	return toks, nil
}

func skipQuoted(s string, i int, q byte) (int, error) {
	for j := i + 1; j < len(s); j++ {
		if s[j] == q {
			if j+1 < len(s) && s[j+1] == q {
				j++
				continue
			}
			return j + 1, nil
		}
	}
	return 0, errors.New("unterminated quoted string")
}

func skipBracket(s string, i int) (int, error) {
	for j := i + 1; j < len(s); j++ {
		if s[j] == ']' {
			return j + 1, nil
		}
	}
	return 0, errors.New("unterminated [identifier]")
}

func sqlWordChar(c byte) bool {
	return c == '_' || c == '$' || c == '#' || c == '.' ||
		(c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c >= 0x80
}

// validateSingleStatement accepts exactly one statement, refusing comments and
// any second statement. It is used for write:true, so the statement shape is
// still predictable while the verb itself is allowed.
func validateSingleStatement(sql string) error {
	s := strings.TrimSpace(sql)
	if s == "" {
		return errors.New("refused: sql is required")
	}
	if len(s) > d1MaxSQLLength {
		return fmt.Errorf("refused: sql is longer than %d characters", d1MaxSQLLength)
	}
	toks, err := scanSQL(s)
	if err != nil {
		return fmt.Errorf("refused: %v", err)
	}
	if len(toks) == 0 {
		return errors.New("refused: empty statement")
	}
	return nil
}

// validateReadOnlySQL accepts exactly one read-only statement: SELECT,
// WITH ... SELECT, PRAGMA, or EXPLAIN. Everything else is refused.
func validateReadOnlySQL(sql string) error {
	s := strings.TrimSpace(sql)
	if err := validateSingleStatement(s); err != nil {
		return err
	}
	toks, _ := scanSQL(s)
	switch toks[0].word {
	case "SELECT":
		return checkSelectBody(toks[1:])
	case "WITH":
		return checkWith(toks[1:])
	case "PRAGMA":
		return nil
	case "EXPLAIN":
		return checkExplain(toks[1:])
	default:
		return fmt.Errorf("refused: only SELECT, WITH ... SELECT, PRAGMA, or EXPLAIN are allowed (got %s); set write:true for a writing statement", toks[0].word)
	}
}

func checkSelectBody(toks []sqlToken) error {
	for _, t := range toks {
		if t.depth == 0 && !t.call && writeVerbs[t.word] {
			return writeRefusal(t.word)
		}
	}
	return nil
}

func checkWith(toks []sqlToken) error {
	for _, t := range toks {
		if !t.call && (t.word == "INSERT" || t.word == "UPDATE" || t.word == "DELETE" || t.word == "REPLACE") {
			return writeRefusal(t.word)
		}
	}
	for _, t := range toks {
		if t.depth != 0 || t.call {
			continue
		}
		switch t.word {
		case "SELECT":
			return checkSelectBody(toks)
		case "INSERT", "UPDATE", "DELETE", "REPLACE":
			return writeRefusal(t.word)
		}
	}
	return errors.New("refused: WITH must end in a SELECT")
}

// checkExplain allows EXPLAIN of a read-only statement.
func checkExplain(toks []sqlToken) error {
	for _, t := range toks {
		if t.depth != 0 || t.call {
			continue
		}
		switch t.word {
		case "QUERY", "SELECT", "WITH", "PRAGMA":
			return nil
		case "INSERT", "UPDATE", "DELETE", "REPLACE":
			return writeRefusal(t.word)
		}
	}
	return errors.New("refused: EXPLAIN must explain a read-only statement")
}

func writeRefusal(kw string) error {
	return fmt.Errorf("refused: %s is not read-only; d1_query only reads (SELECT / WITH ... SELECT / PRAGMA / EXPLAIN) unless write:true is set", kw)
}

// --- D1 JSON output ------------------------------------------------------

// d1Result mirrors one entry of `wrangler d1 execute --json`.
type d1Result struct {
	Results []map[string]any `json:"results"`
	Success bool             `json:"success"`
	Error   string           `json:"error"`
}

func parseD1Rows(stdout string) ([]map[string]any, error) {
	trimmed := strings.TrimSpace(stdout)
	if trimmed == "" {
		return nil, errors.New("empty output")
	}
	if i := strings.IndexAny(trimmed, "[{"); i > 0 {
		trimmed = trimmed[i:]
	}
	if strings.HasPrefix(trimmed, "[") {
		var results []d1Result
		if err := json.Unmarshal([]byte(trimmed), &results); err != nil {
			return nil, err
		}
		var rows []map[string]any
		for _, r := range results {
			if r.Error != "" {
				return nil, errors.New(r.Error)
			}
			rows = append(rows, r.Results...)
		}
		return rows, nil
	}
	var one d1Result
	if err := json.Unmarshal([]byte(trimmed), &one); err != nil {
		return nil, err
	}
	if one.Error != "" {
		return nil, errors.New(one.Error)
	}
	return one.Results, nil
}

// renderD1Rows renders rows as an aligned, header-first table.
func renderD1Rows(rows []map[string]any) string {
	if len(rows) == 0 {
		return ""
	}
	colSet := map[string]bool{}
	for _, r := range rows {
		for k := range r {
			colSet[k] = true
		}
	}
	cols := make([]string, 0, len(colSet))
	for c := range colSet {
		cols = append(cols, c)
	}
	sort.Strings(cols)

	table := make([][]string, 0, len(rows)+1)
	table = append(table, cols)
	widths := make([]int, len(cols))
	for i, c := range cols {
		widths[i] = len(c)
	}
	for _, r := range rows {
		cell := make([]string, len(cols))
		for i, c := range cols {
			cell[i] = d1Cell(r[c])
			if n := len(cell[i]); n > widths[i] {
				widths[i] = n
			}
		}
		table = append(table, cell)
	}
	var b strings.Builder
	for _, row := range table {
		for i, v := range row {
			b.WriteString(v)
			if i < len(row)-1 {
				b.WriteString(strings.Repeat(" ", widths[i]-len(v)+1))
			}
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func d1Cell(v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case string:
		return x
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'g', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		if data, err := json.Marshal(x); err == nil {
			return string(data)
		}
		return fmt.Sprint(x)
	}
}
