package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nemuio-o/createcode/internal/github"
	"github.com/nemuio-o/createcode/internal/gitops"
	"github.com/nemuio-o/createcode/internal/session"
)

var gitActionLocks sync.Map

func writeGitReadFailure(w http.ResponseWriter, title string, err error) {
	if errors.Is(err, gitops.ErrNotRepository) {
		writeProblem(w, http.StatusBadRequest, "not a git repository", "this workspace is not a git repository")
		return
	}
	writeProblem(w, http.StatusBadRequest, title, untrustedDetail(w, err))
}

func gitRoot(r *http.Request) string {
	root := workspaceRoot(r)
	if cwd := strings.TrimSpace(r.URL.Query().Get("cwd")); cwd != "" {
		root = cwd
	}
	if canonical, err := gitops.WorktreeRoot(r.Context(), root); err == nil {
		return canonical
	}
	return root
}

func (s *server) lockPromptWorkspace(ctx context.Context, sessionID, cwd string) (func(), error) {
	return LockWorkspace(ctx, s.st, sessionID, cwd)
}

// LockWorkspace serialises git actions for a workspace root.
func LockWorkspace(ctx context.Context, st *session.Store, sessionID, cwd string) (func(), error) {
	if cwd == "" && sessionID != "" {
		sess, err := st.GetSession(ctx, sessionID)
		if err != nil {
			return nil, err
		}
		cwd = sess.CWD
	}
	if cwd == "" {
		cwd = "."
	}
	root, err := gitops.WorktreeRoot(ctx, cwd)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		root, err = filepath.Abs(cwd)
		if err != nil {
			return nil, err
		}
		if resolved, resolveErr := filepath.EvalSymlinks(root); resolveErr == nil {
			root = resolved
		}
	}
	lock, _ := gitActionLocks.LoadOrStore(strings.ToLower(root), &sync.Mutex{})
	mutex := lock.(*sync.Mutex)
	mutex.Lock()
	return mutex.Unlock, nil
}

func (s *server) handleGitStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(405)
		return
	}
	root := workspaceRoot(r)
	if cwd := strings.TrimSpace(r.URL.Query().Get("cwd")); cwd != "" {
		root = cwd
	}
	if !s.requireWorkspaceSession(w, r, root, r.URL.Query().Get("sessionID")) {
		return
	}
	includeLineStats := false
	if raw := r.URL.Query().Get("includeLineStats"); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid includeLineStats", "includeLineStats must be a boolean")
			return
		}
		includeLineStats = parsed
	}
	includeDiffPreview := false
	if raw := r.URL.Query().Get("includeDiffPreview"); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid includeDiffPreview", "includeDiffPreview must be a boolean")
			return
		}
		includeDiffPreview = parsed
	}
	selectedRepo := gitRoot(r)
	status, err := gitops.Status(r.Context(), selectedRepo)
	if err != nil {
		writeGitReadFailure(w, "git status failed", err)
		return
	}
	if includeLineStats {
		status.LineStats, status.LineStatsTruncated, err = gitops.LineStats(r.Context(), selectedRepo, status.Files)
		if err != nil {
			if errors.Is(err, gitops.ErrNumstatOutputTooLarge) {
				writeProblem(w, http.StatusRequestEntityTooLarge, "git line summary too large", "the selected repository has too many changed-file statistics to return safely")
				return
			}
			writeProblem(w, http.StatusBadRequest, "git line summary failed", untrustedDetail(w, err))
			return
		}
		status.LineStatsAvailable = true
	}
	if includeDiffPreview {
		if hasConflictedFiles(status.Files) {
			status.DiffPreview = &gitops.DiffPreview{
				Available: false,
				Reason:    "A diff preview is unavailable while the repository has unresolved merge conflicts.",
				Files:     []gitops.DiffPreviewFile{},
			}
		} else {
			if !s.authorizeBackupDiff(w, r, selectedRepo, "") || !s.authorizeBackupStagedDiff(w, r, selectedRepo) {
				return
			}
			preview, err := gitops.PreviewDiff(r.Context(), selectedRepo, status.Files)
			if err != nil {
				writeProblem(w, http.StatusBadRequest, "git diff preview failed", untrustedDetail(w, err))
				return
			}
			currentState, err := gitops.State(r.Context(), selectedRepo)
			if err != nil {
				writeProblem(w, http.StatusBadRequest, "git diff preview failed", "the selected workspace could not be revalidated safely")
				return
			}
			if currentState != status.State {
				writeProblem(w, http.StatusConflict, "workspace changed", "the Git worktree changed while the preview was being prepared; refresh and review the latest state")
				return
			}
			status.DiffPreview = &preview
		}
	}
	writeJSON(w, 200, status)
}

func (s *server) handleGitStagePreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	root := workspaceRoot(r)
	if cwd := strings.TrimSpace(r.URL.Query().Get("cwd")); cwd != "" {
		root = cwd
	}
	if !s.requireWorkspaceSession(w, r, root, r.URL.Query().Get("sessionID")) {
		return
	}
	selectedRepo := gitRoot(r)
	if !s.authorizeBackupDiff(w, r, selectedRepo, "") || !s.authorizeBackupStagedDiff(w, r, selectedRepo) {
		return
	}
	var preview gitops.StageHunkPreview
	var err error
	switch r.URL.Query().Get("layer") {
	case "worktree":
		preview, err = gitops.PreviewStageHunks(r.Context(), selectedRepo, r.URL.Query().Get("path"), r.URL.Query().Get("expectedState"))
	case "index":
		preview, err = gitops.PreviewStagedHunks(r.Context(), selectedRepo, r.URL.Query().Get("path"), r.URL.Query().Get("expectedState"))
	default:
		writeProblem(w, http.StatusBadRequest, "invalid Git layer", "layer must be worktree or index")
		return
	}
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, gitops.ErrStateChanged) {
			status = http.StatusConflict
		}
		writeProblem(w, status, "git stage preview failed", untrustedDetail(w, err))
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (s *server) handleGitStageHunks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	var body struct {
		CWD           string `json:"cwd"`
		SessionID     string `json:"sessionID"`
		Path          string `json:"path"`
		Hunks         []int  `json:"hunks"`
		ExpectedState string `json:"expectedState"`
		Confirmed     bool   `json:"confirmed"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid git stage request", "invalid JSON body")
		return
	}
	if !body.Confirmed {
		writeProblem(w, http.StatusConflict, "confirmation required", "review the selected path and hunks before staging")
		return
	}
	root := strings.TrimSpace(body.CWD)
	if root == "" {
		root = workspaceRoot(r)
	}
	if !s.requireWorkspaceSession(w, r, root, body.SessionID) {
		return
	}
	absolute, err := gitops.WorktreeRoot(r.Context(), root)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid workspace", untrustedDetail(w, err))
		return
	}
	lock, _ := gitActionLocks.LoadOrStore(strings.ToLower(absolute), &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	defer lock.(*sync.Mutex).Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	active, err := s.gitWorkspaceActive(ctx, absolute)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "active task check failed", "active workspace tasks could not be checked")
		return
	}
	if active {
		writeProblem(w, http.StatusConflict, "workspace in use", "wait for active tasks before staging selected hunks")
		return
	}
	output, err := gitops.StageHunks(ctx, absolute, body.Path, body.Hunks, body.ExpectedState)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, gitops.ErrStateChanged) {
			status = http.StatusConflict
		}
		writeProblem(w, status, "git stage hunks failed", untrustedDetail(w, err))
		return
	}
	state, err := gitops.Status(ctx, absolute)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "git state unavailable", "the selected workspace state could not be read after staging")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": state, "output": output})
}

func hasConflictedFiles(files []gitops.FileStatus) bool {
	for _, file := range files {
		if file.Conflicted() {
			return true
		}
	}
	return false
}

func (s *server) handleGitHistory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(405)
		return
	}
	if !s.requireWorkspaceSession(w, r, workspaceRoot(r), r.URL.Query().Get("sessionID")) {
		return
	}
	branches := false
	if raw := r.URL.Query().Get("branches"); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid branches", "branches must be a boolean")
			return
		}
		branches = parsed
	}
	offset := 0
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		var err error
		offset, err = strconv.Atoi(raw)
		if err != nil || offset < 0 || offset > 1000000 {
			writeProblem(w, 400, "invalid cursor", "cursor must be a nonnegative offset")
			return
		}
	}
	limit := parseLimit(r.URL.Query().Get("limit"), 30, 100)
	var items []gitops.HistoryItem
	var err error
	if branches {
		items, err = gitops.BranchHistory(r.Context(), gitRoot(r), offset, limit+1)
	} else {
		items, err = gitops.History(r.Context(), gitRoot(r), offset, limit+1)
	}
	if err != nil {
		writeGitReadFailure(w, "git history failed", err)
		return
	}
	next := ""
	if len(items) > limit {
		items = items[:limit]
		next = strconv.Itoa(offset + limit)
	}
	writeJSON(w, 200, map[string]any{"items": items, "nextCursor": next})
}

func (s *server) handleGitFileHistory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	workspace := workspaceRoot(r)
	if !s.requireWorkspaceSession(w, r, workspace, r.URL.Query().Get("sessionID")) {
		return
	}
	rel, ok := cleanWorkspaceRel(r.URL.Query().Get("path"), false)
	if !ok {
		writeProblem(w, http.StatusBadRequest, "invalid path", "path must be a relative file path inside the selected workspace")
		return
	}
	repository := gitRoot(r)
	repositoryAbs, err := filepath.Abs(repository)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "repository unavailable", "selected repository path is invalid")
		return
	}
	workspaceAbs, err := filepath.Abs(workspace)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "workspace unavailable", "selected workspace path is invalid")
		return
	}
	workspaceWithinRepo, err := filepath.Rel(repositoryAbs, workspaceAbs)
	if err != nil || workspaceWithinRepo == ".." || strings.HasPrefix(workspaceWithinRepo, ".."+string(filepath.Separator)) || filepath.IsAbs(workspaceWithinRepo) {
		writeProblem(w, http.StatusBadRequest, "workspace outside repository", "the selected workspace is not inside the resolved repository")
		return
	}
	repoPath := filepath.ToSlash(filepath.Clean(filepath.Join(workspaceWithinRepo, rel)))
	limit := parseLimit(r.URL.Query().Get("limit"), 50, 100)
	page, err := gitops.FileHistory(r.Context(), repositoryAbs, repoPath, limit)
	if err != nil {
		if errors.Is(err, gitops.ErrFileHistoryOutputTooLarge) {
			writeProblem(w, http.StatusRequestEntityTooLarge, "git file history is too large", "The bounded history response exceeded its output limit")
			return
		}
		writeProblem(w, http.StatusBadRequest, "git file history failed", untrustedDetail(w, err))
		return
	}
	page.Path = filepath.ToSlash(rel)
	writeJSON(w, http.StatusOK, page)
}

func (s *server) handleGitShow(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(405)
		return
	}
	if !s.requireWorkspaceSession(w, r, workspaceRoot(r), r.URL.Query().Get("sessionID")) {
		return
	}
	root := gitRoot(r)
	result, err := gitops.Show(r.Context(), root, r.URL.Query().Get("revision"), r.URL.Query().Get("path"))
	if err != nil {
		writeProblem(w, 400, "git show failed", untrustedDetail(w, err))
		return
	}
	for _, key := range []string{"content", "diff"} {
		if text, ok := result[key]; ok && !s.authorizeBackupRead(w, r, []byte(text)) {
			return
		}
	}
	if _, hasDiff := result["diff"]; hasDiff && !s.authorizeBackupDiff(w, r, root, result["revision"]) {
		return
	}
	writeJSON(w, 200, result)
}

func (s *server) handleGitBranches(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(405)
		return
	}
	if !s.requireWorkspaceSession(w, r, workspaceRoot(r), r.URL.Query().Get("sessionID")) {
		return
	}
	items, err := gitops.Branches(r.Context(), gitRoot(r))
	if err != nil {
		writeGitReadFailure(w, "git branches failed", err)
		return
	}
	if items == nil {
		items = []string{}
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

type branchAdminItem struct {
	Name              string `json:"name"`
	Local             bool   `json:"local"`
	Remote            bool   `json:"remote"`
	Commit            string `json:"commit"`
	LastCommitAt      string `json:"lastCommitAt"`
	Subject           string `json:"subject"`
	Upstream          string `json:"upstream"`
	Ahead             *int   `json:"ahead"`
	Behind            *int   `json:"behind"`
	Protected         *bool  `json:"protected"`
	RemoteCommit      string `json:"remoteCommit,omitempty"`
	RemoteLastCommit  string `json:"remoteLastCommitAt,omitempty"`
	RemoteCommitTitle string `json:"remoteSubject,omitempty"`
}

// handleGitBranchAdmin returns local branch snapshots and, when GitHub CLI
// access is available for the selected repository, the corresponding live
// remote commit/protection metadata. It is read-only and never fetches or
// deletes refs.
func (s *server) handleGitBranchAdmin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	requestedRoot := workspaceRoot(r)
	if cwd := strings.TrimSpace(r.URL.Query().Get("cwd")); cwd != "" {
		requestedRoot = cwd
	}
	if !s.requireWorkspaceSession(w, r, requestedRoot, r.URL.Query().Get("sessionID")) {
		return
	}
	root := gitRoot(r)
	limit := parseLimit(r.URL.Query().Get("limit"), 100, 100)
	local, localTruncated, err := gitops.BranchSummaries(r.Context(), root, limit)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "git branch summary failed", untrustedDetail(w, err))
		return
	}
	items := make([]branchAdminItem, 0, len(local))
	byName := make(map[string]int, len(local))
	for _, branch := range local {
		byName[branch.Name] = len(items)
		items = append(items, branchAdminItem{
			Name: branch.Name, Local: true, Commit: branch.Commit,
			LastCommitAt: branch.LastCommitAt, Subject: branch.Subject, Upstream: branch.Upstream,
			Ahead: branch.Ahead, Behind: branch.Behind,
		})
	}
	remoteAvailable := false
	remoteTruncated := false
	repository, defaultBranch := "", ""
	remote, remoteErr := github.Branches(r.Context(), s.gh, root, limit)
	if remoteErr == nil {
		remoteAvailable = true
		remoteTruncated = remote.Truncated
		repository, defaultBranch = remote.Repository, remote.DefaultBranch
		for _, branch := range remote.Items {
			protected := branch.Protected
			if index, ok := byName[branch.Name]; ok {
				items[index].Remote = true
				items[index].Protected = &protected
				items[index].RemoteCommit = branch.Commit
				items[index].RemoteLastCommit = branch.LastCommitAt
				items[index].RemoteCommitTitle = branch.Subject
				continue
			}
			items = append(items, branchAdminItem{
				Name: branch.Name, Remote: true, Commit: branch.Commit,
				LastCommitAt: branch.LastCommitAt, Subject: branch.Subject, Protected: &protected,
			})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items, "localTruncated": localTruncated, "remoteTruncated": remoteTruncated,
		"remoteAvailable": remoteAvailable, "repository": repository, "defaultBranch": defaultBranch,
	})
}

func (s *server) gitWorkspaceActive(ctx context.Context, root string) (bool, error) {
	if s.ledger == nil {
		return false, nil
	}
	rows, err := s.st.DB().QueryContext(ctx, `SELECT COALESCE(NULLIF(r.cwd,''),s.cwd,'') FROM run r LEFT JOIN sessions s ON s.id=r.session_id WHERE r.status IN ('pending','running')`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	root, err = filepath.Abs(root)
	if err != nil {
		return false, err
	}
	for rows.Next() {
		var target string
		if err := rows.Scan(&target); err != nil {
			return false, err
		}
		if target == "" {
			return true, nil
		}
		cwd, err := filepath.Abs(target)
		if err != nil {
			return false, err
		}
		cwd, err = filepath.EvalSymlinks(cwd)
		if err != nil {
			return false, err
		}
		rel, err := filepath.Rel(root, cwd)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true, nil
		}
	}
	return false, rows.Err()
}

func (s *server) handleGitAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	var body struct {
		CWD       string `json:"cwd"`
		SessionID string `json:"sessionID"`
		gitops.Action
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		writeProblem(w, 400, "invalid git action", err.Error())
		return
	}
	root := strings.TrimSpace(body.CWD)
	if root == "" {
		root = workspaceRoot(r)
	}
	if !s.requireWorkspaceSession(w, r, root, body.SessionID) {
		return
	}
	absolute, err := gitops.WorktreeRoot(r.Context(), root)
	if err != nil {
		writeProblem(w, 400, "invalid workspace", untrustedDetail(w, err))
		return
	}
	lock, _ := gitActionLocks.LoadOrStore(strings.ToLower(absolute), &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	defer lock.(*sync.Mutex).Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	if body.Action.Action == "switch" || body.Action.Action == "restore" || body.Action.Action == "pull" || body.Action.Action == "stash" {
		active, err := s.gitWorkspaceActive(ctx, absolute)
		if err != nil {
			writeProblem(w, 500, "active task check failed", err.Error())
			return
		}
		if active {
			writeProblem(w, 409, "workspace in use", "Wait for active tasks before changing their workspace")
			return
		}
	}
	output, actionErr := gitops.Apply(ctx, absolute, body.Action)
	status, stateErr := gitops.Status(ctx, absolute)
	if actionErr != nil {
		code := http.StatusConflict
		if stateErr != nil {
			code = http.StatusBadRequest
		}
		title := "git action failed"
		if errors.Is(actionErr, gitops.ErrStateChanged) {
			title = "repository state changed"
		}
		if errors.Is(actionErr, gitops.ErrConfirmationRequired) {
			title = "confirmation required"
		}
		writeJSON(w, code, map[string]any{"status": code, "title": title, "detail": untrustedDetail(w, actionErr), "state": status, "output": output})
		return
	}
	if stateErr != nil {
		writeProblem(w, 500, "git state unavailable", stateErr.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"status": status, "output": output})
}
