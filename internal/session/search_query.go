package session

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

type SearchValidationError struct{ Message string }

func (e *SearchValidationError) Error() string { return e.Message }
func invalidSearch(format string, args ...any) error {
	return &SearchValidationError{Message: fmt.Sprintf(format, args...)}
}

type searchPageCursor struct {
	Fingerprint string `json:"f"`
	Sort        string `json:"s"`
	UpdatedAt   int64  `json:"t"`
	ID          string `json:"i"`
	MatchCount  int    `json:"m"`
}

func (s *Store) SearchDocuments(ctx context.Context, query string, req SearchRequest) ([]SearchDocument, string, bool, error) {
	if !utf8.ValidString(query) {
		return nil, "", false, invalidSearch("query must be valid UTF-8")
	}
	query = strings.ToLower(query)
	if strings.TrimSpace(query) == "" {
		return []SearchDocument{}, "", false, nil
	}
	if utf8.RuneCountInString(query) > 512 {
		return nil, "", false, invalidSearch("query exceeds 512 characters")
	}
	if req.Limit <= 0 || req.Limit > 200 {
		req.Limit = 50
	}
	if req.Sort == "" {
		req.Sort = "newest"
	}
	if req.Sort != "newest" && req.Sort != "oldest" && req.Sort != "relevance" {
		return nil, "", false, invalidSearch("invalid sort")
	}
	if req.Speaker != "" && req.Speaker != "user" && req.Speaker != "assistant" {
		return nil, "", false, invalidSearch("invalid speaker")
	}
	if req.Status != "" && req.Status != "running" && req.Status != "in_progress" && req.Status != "waiting" && req.Status != "completed" && req.Status != "error" {
		return nil, "", false, invalidSearch("invalid status")
	}
	if err := s.ensureRunIntentSearchIndex(ctx); err != nil {
		return nil, "", false, err
	}
	if err := s.ensureSearchIndexIntegrity(ctx); err != nil {
		return nil, "", false, err
	}
	if err := s.reindexDirtySearchDocs(ctx); err != nil {
		return nil, "", false, err
	}

	where := []string{}
	args := []any{}
	if req.SessionID != "" {
		where = append(where, "d.session_id=? AND d.kind IN ('message','log')")
		args = append(args, req.SessionID)
	}
	if !req.IncludeTrashed {
		where = append(where, `(d.session_id='' OR NOT EXISTS (
			SELECT 1 FROM trashed_sessions t WHERE t.session_id=d.session_id
		))`)
	}
	if req.Project != "" {
		where = append(where, "d.project_path=?")
		args = append(args, req.Project)
	}
	if req.TemporarySessionSubject != "" {
		where = append(where, `(d.session_id='' OR NOT EXISTS (
			SELECT 1 FROM temporary_session_operations o WHERE o.session_id=d.session_id
		) OR EXISTS (
			SELECT 1 FROM temporary_session_operations o WHERE o.session_id=d.session_id AND o.owner_subject=?
		))`)
		args = append(args, req.TemporarySessionSubject)
	}
	if req.Since > 0 {
		where = append(where, "d.updated_at>=?")
		args = append(args, req.Since)
	}
	if req.Until > 0 {
		where = append(where, "d.updated_at<=?")
		args = append(args, req.Until)
	}
	if req.Speaker != "" {
		where = append(where, "(d.kind!='message' OR d.role=?)")
		args = append(args, req.Speaker)
	}
	if len(req.Kinds) > 0 {
		kindSet := map[string]bool{}
		for _, kind := range req.Kinds {
			if kind != "message" && kind != "log" && kind != "session" && kind != "project" {
				return nil, "", false, invalidSearch("invalid kind")
			}
			kindSet[kind] = true
		}
		kinds := make([]string, 0, len(kindSet))
		for kind := range kindSet {
			kinds = append(kinds, kind)
		}
		sort.Strings(kinds)
		marks := make([]string, len(kinds))
		for i, k := range kinds {
			marks[i] = "?"
			args = append(args, k)
		}
		where = append(where, "d.kind IN ("+strings.Join(marks, ",")+")")
	}
	switch req.Status {
	case "running", "in_progress":
		where = append(where, `EXISTS (SELECT 1 FROM run r WHERE r.session_id=d.session_id AND r.status IN ('pending','running'))`)
	case "waiting":
		where = append(where, `EXISTS (SELECT 1 FROM approvals a WHERE a.session=d.session_id AND a.status='pending')`)
	case "completed":
		where = append(where, `EXISTS (SELECT 1 FROM run r WHERE r.session_id=d.session_id AND r.status='completed')`)
	case "error":
		where = append(where, `EXISTS (SELECT 1 FROM run r WHERE r.session_id=d.session_id AND r.status IN ('failed','interrupted_unknown'))`)
	}
	where = append(where, "instr(d.search_text,?)>0")
	args = append(args, query)
	grams := queryNgrams(query)
	if len(grams) > 0 {
		marks := make([]string, len(grams))
		for i, g := range grams {
			marks[i] = "?"
			args = append(args, g)
		}
		where = append(where, `d.id IN (SELECT doc_id FROM search_ngrams WHERE term IN (`+strings.Join(marks, ",")+`) GROUP BY doc_id HAVING COUNT(DISTINCT term)=?)`)
		args = append(args, len(grams))
	}
	fingerprint := searchRequestFingerprint(query, req)
	countExpr := `((length(d.search_text)-length(replace(d.search_text,?,'')))/length(?))`
	args = append([]any{query, query}, args...)
	base := `SELECT d.id,d.kind,d.session_id,d.project_path,d.seq,d.event_id,d.role,d.title,d.updated_at,d.body,` + countExpr + ` AS match_count,d.run_id,d.intent_id,d.tool,d.actor,d.outcome FROM search_documents d WHERE ` + strings.Join(where, " AND ")
	if req.Cursor != "" {
		c, err := decodePageCursor(req.Cursor)
		if err != nil || c.Fingerprint != fingerprint || c.Sort != req.Sort {
			return nil, "", false, invalidSearch("invalid cursor")
		}
		switch req.Sort {
		case "newest":
			base = `SELECT * FROM (` + base + `) hits WHERE updated_at<? OR (updated_at=? AND id>?)`
			args = append(args, c.UpdatedAt, c.UpdatedAt, c.ID)
		case "oldest":
			base = `SELECT * FROM (` + base + `) hits WHERE updated_at>? OR (updated_at=? AND id>?)`
			args = append(args, c.UpdatedAt, c.UpdatedAt, c.ID)
		case "relevance":
			base = `SELECT * FROM (` + base + `) hits WHERE match_count<? OR (match_count=? AND (updated_at<? OR (updated_at=? AND id>?)))`
			args = append(args, c.MatchCount, c.MatchCount, c.UpdatedAt, c.UpdatedAt, c.ID)
		}
	}
	order := ` ORDER BY updated_at DESC,id ASC`
	if req.Sort == "oldest" {
		order = ` ORDER BY updated_at ASC,id ASC`
	}
	if req.Sort == "relevance" {
		order = ` ORDER BY match_count DESC,updated_at DESC,id ASC`
	}
	args = append(args, req.Limit+1)
	rows, err := s.db.QueryContext(ctx, base+order+` LIMIT ?`, args...)
	if err != nil {
		return nil, "", false, err
	}
	defer rows.Close()
	items := make([]SearchDocument, 0, req.Limit+1)
	for rows.Next() {
		var d SearchDocument
		var sessionID, projectPath, role, title, body string
		var seq, eventID sql.NullInt64
		if err := rows.Scan(&d.ID, &d.Kind, &sessionID, &projectPath, &seq, &eventID, &role, &title, &d.UpdatedAt, &body, &d.MatchCount, &d.RunID, &d.IntentID, &d.Tool, &d.Actor, &d.Outcome); err != nil {
			return nil, "", false, err
		}
		d.SessionID = sessionID
		d.ProjectPath = projectPath
		d.Role = role
		d.Title = title
		if seq.Valid {
			v := int(seq.Int64)
			d.Seq = &v
		}
		if eventID.Valid {
			d.EventID = &eventID.Int64
		}
		snippetSource := body
		if !strings.Contains(strings.ToLower(snippetSource), query) {
			snippetSource = title
		}
		d.Snippet = searchSnippet(snippetSource, query)
		items = append(items, d)
	}
	if err := rows.Err(); err != nil {
		return nil, "", false, err
	}
	hasMore := len(items) > req.Limit
	if hasMore {
		items = items[:req.Limit]
	}
	next := ""
	if hasMore && len(items) > 0 {
		last := items[len(items)-1]
		next = encodePageCursor(searchPageCursor{Fingerprint: fingerprint, Sort: req.Sort, UpdatedAt: last.UpdatedAt, ID: last.ID, MatchCount: last.MatchCount})
	}
	return items, next, hasMore, nil
}

func searchRequestFingerprint(q string, r SearchRequest) string {
	k := append([]string{}, r.Kinds...)
	sort.Strings(k)
	return strings.Join([]string{q, r.SessionID, r.Project, strings.Join(k, ","), fmt.Sprint(r.Since), fmt.Sprint(r.Until), r.Speaker, r.Status, r.Sort, r.TemporarySessionSubject, fmt.Sprint(r.IncludeTrashed)}, "\x00")
}
func encodePageCursor(c searchPageCursor) string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}
func decodePageCursor(v string) (searchPageCursor, error) {
	b, e := base64.RawURLEncoding.DecodeString(v)
	if e != nil {
		return searchPageCursor{}, e
	}
	var c searchPageCursor
	e = json.Unmarshal(b, &c)
	return c, e
}

func queryNgrams(q string) []string {
	r := []rune(q)
	seen := map[string]bool{}
	out := []string{}
	n := len(r)
	if n > 3 {
		n = 3
	}
	for i := 0; i+n <= len(r); i++ {
		g := searchGram(n, r[i:i+n])
		if !seen[g] {
			seen[g] = true
			out = append(out, g)
		}
	}
	return out
}

func searchGram(n int, r []rune) string { return fmt.Sprintf("%d:%s", n, string(r)) }
