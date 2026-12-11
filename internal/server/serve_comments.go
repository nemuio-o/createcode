package server

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/session"
)

type persistedPromptKey struct{}

func commentETag(c session.DiffComment) string {
	raw, _ := json.Marshal(c)
	return fmt.Sprintf("\"%x\"", sha256.Sum256(raw))
}

func (s *server) currentComment(ctx context.Context, sessionID string, id int64) (session.DiffComment, error) {
	c, err := s.st.GetDiffComment(ctx, sessionID, id)
	if err != nil {
		return c, err
	}
	if c.ResponseRunID != "" && s.ledger != nil {
		if rn, e := s.ledger.GetRun(ctx, c.ResponseRunID); e == nil && rn != nil {
			c.ResponseState = rn.Status
		}
	}
	return c, nil
}

func (s *server) handleDiffComments(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.st.GetSession(r.Context(), id); err != nil {
		writeProblem(w, 404, "session not found", "select an existing session")
		return
	}
	if r.Method == http.MethodGet {
		list, err := s.st.ListDiffComments(r.Context(), id, r.URL.Query().Get("file"))
		if err != nil {
			writeProblem(w, 500, "comments unavailable", err.Error())
			return
		}
		for i := range list {
			if c, e := s.currentComment(r.Context(), id, list[i].ID); e == nil {
				list[i] = c
			}
		}
		writeJSON(w, 200, map[string]any{"items": list})
		return
	}
	if r.Method != http.MethodPost {
		writeProblem(w, 405, "method not allowed", "use GET or POST")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	var input struct {
		File     string `json:"file"`
		Line     int    `json:"line"`
		Side     string `json:"side"`
		Body     string `json:"body"`
		OldLine  int    `json:"oldLine"`
		NewLine  int    `json:"newLine"`
		Code     string `json:"code"`
		Revision string `json:"revision"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeProblem(w, 400, "invalid comment", "invalid JSON body")
		return
	}
	if strings.TrimSpace(input.File) == "" || strings.TrimSpace(input.Body) == "" || input.Line < 0 || input.OldLine < 0 || input.NewLine < 0 {
		writeProblem(w, 400, "invalid comment", "file, comment text and nonnegative line positions are required")
		return
	}
	cid, err := s.st.AddDiffComment(r.Context(), session.DiffComment{SessionID: id, File: input.File, Line: input.Line, Side: input.Side, Body: input.Body, Author: s.actorOf(r), OldLine: input.OldLine, NewLine: input.NewLine, Code: input.Code, Revision: input.Revision})
	if err != nil {
		writeProblem(w, 400, "comment not saved", err.Error())
		return
	}
	c, _ := s.currentComment(r.Context(), id, cid)
	_, responseError := s.admitCommentResponse(r, c)
	if responseError != nil {
		_, _ = s.st.DB().ExecContext(r.Context(), `UPDATE diff_comments SET response_state='failed',version=version+1 WHERE id=? AND session_id=? AND response_run_id=''`, c.ID, c.SessionID)
	}
	c, _ = s.currentComment(r.Context(), id, cid)
	result := map[string]any{"comment": c}
	if responseError != nil {
		result["responseError"] = responseError.Error()
	}
	w.Header().Set("ETag", commentETag(c))
	writeJSON(w, 201, result)
	s.emitSession(id, "notice", map[string]any{"commentID": cid})
}

func (s *server) handleDiffCommentItem(w http.ResponseWriter, r *http.Request) {
	cid, err := strconv.ParseInt(r.PathValue("cid"), 10, 64)
	if err != nil {
		writeProblem(w, 400, "invalid comment", "invalid comment ID")
		return
	}
	c, err := s.currentComment(r.Context(), r.PathValue("id"), cid)
	if err != nil {
		writeProblem(w, 404, "comment not found", "comment does not belong to this session")
		return
	}
	if r.Method == http.MethodGet {
		w.Header().Set("ETag", commentETag(c))
		writeJSON(w, 200, c)
		return
	}
	if r.Method == http.MethodDelete {
		s.handleSessionCommentDelete(w, r)
		return
	}
	if r.Method != http.MethodPatch {
		writeProblem(w, 405, "method not allowed", "use GET, PATCH or DELETE")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	if r.Header.Get("If-Match") == "" {
		writeProblem(w, 428, "precondition required", "read the comment and provide its ETag")
		return
	}
	if r.Header.Get("If-Match") != commentETag(c) {
		writeProblem(w, 412, "comment changed", "reload the comment before updating")
		return
	}
	var patch struct {
		File        *string `json:"file"`
		Side        *string `json:"side"`
		Resolved    *bool   `json:"resolved"`
		AnchorState *string `json:"anchorState"`
		Line        *int    `json:"line"`
		OldLine     *int    `json:"oldLine"`
		NewLine     *int    `json:"newLine"`
		Code        *string `json:"code"`
		Revision    *string `json:"revision"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeProblem(w, 400, "invalid patch", "invalid JSON body")
		return
	}
	if patch.Resolved != nil {
		c.Resolved = *patch.Resolved
	}
	if patch.File != nil {
		if _, ok := safeJoin(".", *patch.File); !ok {
			writeProblem(w, 400, "invalid file", "select a workspace-relative file path")
			return
		}
		c.File = *patch.File
	}
	if patch.Side != nil {
		if *patch.Side != "old" && *patch.Side != "new" {
			writeProblem(w, 400, "invalid side", "use old or new")
			return
		}
		c.Side = *patch.Side
	}
	if patch.AnchorState != nil {
		if *patch.AnchorState != "matched" && *patch.AnchorState != "uncertain" {
			writeProblem(w, 400, "invalid anchor", "use matched or uncertain")
			return
		}
		c.AnchorState = *patch.AnchorState
	}
	if patch.Line != nil {
		c.Line = *patch.Line
	}
	if patch.OldLine != nil {
		c.OldLine = *patch.OldLine
	}
	if patch.NewLine != nil {
		c.NewLine = *patch.NewLine
	}
	if patch.Code != nil {
		c.Code = *patch.Code
	}
	if patch.Revision != nil {
		c.Revision = *patch.Revision
	}
	if c.Line < 0 || c.OldLine < 0 || c.NewLine < 0 {
		writeProblem(w, 400, "invalid position", "line positions cannot be negative")
		return
	}
	ok, err := s.st.UpdateDiffComment(r.Context(), c, c.Version)
	if err != nil {
		writeProblem(w, 500, "update failed", err.Error())
		return
	}
	if !ok {
		writeProblem(w, 412, "comment changed", "reload the comment before updating")
		return
	}
	c, _ = s.currentComment(r.Context(), c.SessionID, c.ID)
	w.Header().Set("ETag", commentETag(c))
	writeJSON(w, 200, c)
}

func (s *server) handleDiffCommentRespond(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, 405, "method not allowed", "use POST")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	cid, err := strconv.ParseInt(r.PathValue("cid"), 10, 64)
	if err != nil {
		writeProblem(w, 400, "invalid comment", "invalid comment ID")
		return
	}
	c, err := s.currentComment(r.Context(), r.PathValue("id"), cid)
	if err != nil {
		writeProblem(w, 404, "comment not found", "comment does not belong to this session")
		return
	}
	runID, err := s.admitCommentResponse(r, c)
	if err != nil {
		writeProblem(w, 503, "response not started", err.Error())
		return
	}
	c, _ = s.currentComment(r.Context(), c.SessionID, c.ID)
	writeJSON(w, 202, map[string]any{"comment": c, "runID": runID})
}

func (s *server) admitCommentResponse(r *http.Request, c session.DiffComment) (string, error) {
	if s.ledger == nil {
		return "", errors.New("run service is unavailable; comment remains saved")
	}
	unlockWorkspace, err := s.lockPromptWorkspace(r.Context(), c.SessionID, "")
	if err != nil {
		return "", err
	}
	defer unlockWorkspace()
	select {
	case s.sem <- struct{}{}:
	default:
		return "", errors.New("server is busy; retry the saved comment response")
	}
	release := func() { <-s.sem }
	ctx := r.Context()
	// The run and comment link commit together so a lost HTTP response cannot admit a second run.
	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		release()
		return "", err
	}
	defer tx.Rollback()
	var previous string
	if err = tx.QueryRowContext(ctx, `SELECT response_run_id,file,line,side,body,old_line,new_line,code,revision FROM diff_comments WHERE id=? AND session_id=?`, c.ID, c.SessionID).Scan(&previous, &c.File, &c.Line, &c.Side, &c.Body, &c.OldLine, &c.NewLine, &c.Code, &c.Revision); err != nil {
		release()
		return "", err
	}
	if previous != "" {
		var state string
		if e := tx.QueryRowContext(ctx, `SELECT status FROM run WHERE id=?`, previous).Scan(&state); e != nil && !errors.Is(e, sql.ErrNoRows) {
			release()
			return "", e
		} else if errors.Is(e, sql.ErrNoRows) || state == run.StatusInterrupted {
			release()
			return "", errors.New("the previous response has an uncertain outcome; inspect its run before starting another response")
		} else if e == nil && (state == run.StatusPending || state == run.StatusRunning || state == run.StatusCompleted) {
			release()
			return previous, nil
		}
	}
	var cwd string
	if err = tx.QueryRowContext(ctx, `SELECT cwd FROM sessions WHERE id=?`, c.SessionID).Scan(&cwd); err != nil {
		release()
		return "", err
	}
	runID := "run_" + newRequestID()
	now := time.Now().UnixMilli()
	prompt := session.DiffCommentPrompt(c)
	if _, err = tx.ExecContext(ctx, `INSERT INTO run(id,session_id,parent_run_id,status,kind,prompt,mode,cwd,time_created,time_updated) VALUES(?,?,'',?,'agent',?,?,?,?,?)`, runID, c.SessionID, run.StatusPending, prompt, agent.ModePlan, cwd, now, now); err != nil {
		release()
		return "", err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE diff_comments SET response_run_id=?,response_state='pending',version=version+1 WHERE id=? AND session_id=?`, runID, c.ID, c.SessionID); err != nil {
		release()
		return "", err
	}
	if err = tx.Commit(); err != nil {
		release()
		return "", err
	}
	s.emitSession(c.SessionID, "prompt", map[string]string{"runID": runID, "status": "accepted"})
	s.startAsyncRun(runID, c.SessionID, cwd, prompt, nil, nil, nil, agent.ModePlan, "", promptPlan{}, s.actorOf(r), true, nil, release)
	return runID, nil
}
