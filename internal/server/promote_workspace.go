package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/session"
)

type PromoteRequest struct {
	ProjectPath string   `json:"projectPath"`
	DryRun      bool     `json:"dryRun"`
	Overwrite   []string `json:"overwrite"`
}

type PromoteResponse struct {
	SessionID         string   `json:"sessionID"`
	ProjectPath       string   `json:"projectPath"`
	DryRun            bool     `json:"dryRun"`
	Files             []string `json:"files"`
	Conflicts         []string `json:"conflicts"`
	Overwritten       []string `json:"overwritten,omitempty"`
	Copied            []string `json:"copied,omitempty"`
	DestinationHasGit bool     `json:"destinationHasGit"`
	CleanupWarning    string   `json:"cleanupWarning,omitempty"`
}

type PromoteFailure struct {
	Status int
	Code   string
	Detail string
	Copied []string
}

func (e *PromoteFailure) Error() string { return e.Detail }

func promoteFail(status int, code, detail string) *PromoteFailure {
	return &PromoteFailure{Status: status, Code: code, Detail: detail}
}

type promoteEntry struct {
	Rel     string
	IsDir   bool
	Mode    os.FileMode
	Size    int64
	ModTime time.Time
}

type promotePlan struct {
	Entries           []promoteEntry
	Files             []string
	Conflicts         []string
	DestinationHasGit bool
}

// promoteCopyHook is replaced in tests to simulate a copy failure.
var promoteCopyHook func(rel string) error

func temporaryWorkspaceDir(root, sessionID string) (string, error) {
	if !validTemporaryWorkspaceID(sessionID) {
		return "", promoteFail(http.StatusConflict, "temporary workspace", "the temporary thread has an invalid workspace id")
	}
	if strings.TrimSpace(root) == "" {
		return "", promoteFail(http.StatusInternalServerError, "temporary workspace", "the temporary workspace root is not configured")
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", promoteFail(http.StatusInternalServerError, "temporary workspace", err.Error())
	}
	rootInfo, err := os.Lstat(rootAbs)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return "", promoteFail(http.StatusConflict, "temporary workspace", "the temporary workspace root is unavailable")
	}
	workspace := filepath.Join(rootAbs, sessionID)
	if relative, relErr := filepath.Rel(rootAbs, workspace); relErr != nil || relative != sessionID {
		return "", promoteFail(http.StatusConflict, "temporary workspace", "the temporary workspace escaped its managed root")
	}
	info, err := os.Lstat(workspace)
	if errors.Is(err, os.ErrNotExist) {
		return "", promoteFail(http.StatusConflict, "temporary workspace", "the temporary folder is missing")
	}
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", promoteFail(http.StatusConflict, "temporary workspace", "the temporary folder is not a private directory")
	}
	resolvedRoot, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return "", promoteFail(http.StatusConflict, "temporary workspace", err.Error())
	}
	resolvedWorkspace, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		return "", promoteFail(http.StatusConflict, "temporary workspace", err.Error())
	}
	if resolvedWorkspace != filepath.Join(resolvedRoot, sessionID) {
		return "", promoteFail(http.StatusConflict, "temporary workspace", "the temporary workspace escaped its managed root")
	}
	return workspace, nil
}

func destinationCaseInsensitive(dir string) bool {
	fallback := runtime.GOOS == "windows" || runtime.GOOS == "darwin"
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return fallback
	}
	alt := toggleASCIICase(dir)
	if alt == dir {
		return fallback
	}
	altInfo, err := os.Stat(alt)
	if err != nil {
		return false
	}
	return os.SameFile(info, altInfo)
}

func toggleASCIICase(path string) string {
	bytes := []byte(path)
	changed := false
	for i, c := range bytes {
		switch {
		case c >= 'a' && c <= 'z':
			bytes[i] = c - 'a' + 'A'
			changed = true
		case c >= 'A' && c <= 'Z':
			bytes[i] = c - 'A' + 'a'
			changed = true
		}
	}
	if !changed {
		return path
	}
	return string(bytes)
}

func detectPromoteCaseCollisions(entries []promoteEntry, insensitive bool) (string, string, bool) {
	if !insensitive {
		return "", "", false
	}
	seen := map[string]string{}
	for _, entry := range entries {
		key := strings.ToLower(entry.Rel)
		if previous, ok := seen[key]; ok && previous != entry.Rel {
			return previous, entry.Rel, true
		}
		seen[key] = entry.Rel
	}
	return "", "", false
}

func scanPromoteSource(root string) ([]promoteEntry, error) {
	var entries []promoteEntry
	var walk func(dir, rel string) error
	walk = func(dir, rel string) error {
		items, err := os.ReadDir(dir)
		if err != nil {
			return promoteFail(http.StatusInternalServerError, "promote failed", "reading the temporary folder failed: "+err.Error())
		}
		for _, item := range items {
			name := item.Name()
			full := filepath.Join(dir, name)
			info, err := os.Lstat(full)
			if err != nil {
				return promoteFail(http.StatusInternalServerError, "promote failed", "reading the temporary folder failed: "+err.Error())
			}
			childRel := name
			if rel != "" {
				childRel = rel + "/" + name
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return promoteFail(http.StatusUnprocessableEntity, "symbolic link", "the temporary folder contains a symbolic link and cannot be copied safely: "+childRel)
			}
			if name == ".git" {
				return promoteFail(http.StatusConflict, "git folder", "the temporary folder contains .git; move or remove it before moving the thread to a project")
			}
			switch {
			case info.IsDir():
				entries = append(entries, promoteEntry{Rel: childRel, IsDir: true, Mode: info.Mode()})
				if err := walk(full, childRel); err != nil {
					return err
				}
			case info.Mode().IsRegular():
				entries = append(entries, promoteEntry{Rel: childRel, IsDir: false, Mode: info.Mode(), Size: info.Size(), ModTime: info.ModTime()})
			default:
				return promoteFail(http.StatusUnprocessableEntity, "special file", "the temporary folder contains a file that cannot be copied: "+childRel)
			}
		}
		return nil
	}
	if err := walk(root, ""); err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Rel < entries[j].Rel })
	return entries, nil
}

func buildPromotePlan(sourceRoot, destinationRoot string) (*promotePlan, error) {
	entries, err := scanPromoteSource(sourceRoot)
	if err != nil {
		return nil, err
	}
	insensitive := destinationCaseInsensitive(destinationRoot)
	if a, b, collision := detectPromoteCaseCollisions(entries, insensitive); collision {
		return nil, promoteFail(http.StatusConflict, "case collision", fmt.Sprintf("the temporary folder has names that collide on the destination file system: %s and %s", a, b))
	}
	plan := &promotePlan{Entries: entries, Files: []string{}, Conflicts: []string{}}
	if info, err := os.Lstat(filepath.Join(destinationRoot, ".git")); err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
		plan.DestinationHasGit = true
	}
	for _, entry := range entries {
		destination := filepath.Join(destinationRoot, filepath.FromSlash(entry.Rel))
		info, err := os.Lstat(destination)
		if errors.Is(err, os.ErrNotExist) {
			if !entry.IsDir {
				plan.Files = append(plan.Files, entry.Rel)
			}
			continue
		}
		if err != nil {
			return nil, promoteFail(http.StatusInternalServerError, "promote failed", "checking the destination failed: "+err.Error())
		}
		if entry.IsDir {
			if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
				return nil, promoteFail(http.StatusConflict, "type conflict", "the destination has a file or symbolic link where a folder is needed: "+entry.Rel)
			}
			continue
		}
		plan.Files = append(plan.Files, entry.Rel)
		if info.Mode()&os.ModeSymlink != 0 || info.IsDir() || !info.Mode().IsRegular() {
			return nil, promoteFail(http.StatusConflict, "type conflict", "the destination has a folder or special file where a file is needed: "+entry.Rel)
		}
		plan.Conflicts = append(plan.Conflicts, entry.Rel)
	}
	sort.Strings(plan.Files)
	sort.Strings(plan.Conflicts)
	return plan, nil
}

func copyPromoteFile(source, destination string, perm os.FileMode) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(destination), ".promote-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if runtime.GOOS != "windows" && perm != 0 {
		if err := os.Chmod(tmpName, perm.Perm()); err != nil {
			return err
		}
	}
	if err := os.Rename(tmpName, destination); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func copyPromoteFiles(sourceRoot, destinationRoot string, plan *promotePlan, overwrite map[string]bool) ([]string, []string, error) {
	copied := []string{}
	overwritten := []string{}
	for _, entry := range plan.Entries {
		destination := filepath.Join(destinationRoot, filepath.FromSlash(entry.Rel))
		if entry.IsDir {
			if info, err := os.Lstat(destination); err == nil {
				if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
					return copied, overwritten, promoteFail(http.StatusConflict, "type conflict", "the destination has a file or symbolic link where a folder is needed: "+entry.Rel)
				}
				continue
			} else if !errors.Is(err, os.ErrNotExist) {
				return copied, overwritten, promoteFail(http.StatusInternalServerError, "promote failed", err.Error())
			}
			if err := os.Mkdir(destination, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
				failure := promoteFail(http.StatusInternalServerError, "promote failed", "creating "+entry.Rel+" failed: "+err.Error())
				failure.Copied = append([]string{}, copied...)
				return copied, overwritten, failure
			}
			continue
		}
		if promoteCopyHook != nil {
			if err := promoteCopyHook(entry.Rel); err != nil {
				failure := promoteFail(http.StatusInternalServerError, "promote failed", "copying "+entry.Rel+" failed: "+err.Error())
				failure.Copied = append([]string{}, copied...)
				return copied, overwritten, failure
			}
		}
		existed := false
		if info, err := os.Lstat(destination); err == nil {
			if !overwrite[entry.Rel] {
				failure := promoteFail(http.StatusConflict, "file exists", "the destination already has a file: "+entry.Rel)
				failure.Copied = append([]string{}, copied...)
				return copied, overwritten, failure
			}
			if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
				return copied, overwritten, promoteFail(http.StatusConflict, "type conflict", "the destination path is not a regular file: "+entry.Rel)
			}
			existed = true
		} else if !errors.Is(err, os.ErrNotExist) {
			failure := promoteFail(http.StatusInternalServerError, "promote failed", err.Error())
			failure.Copied = append([]string{}, copied...)
			return copied, overwritten, failure
		}
		source := filepath.Join(sourceRoot, filepath.FromSlash(entry.Rel))
		if err := copyPromoteFile(source, destination, entry.Mode); err != nil {
			failure := promoteFail(http.StatusInternalServerError, "promote failed", "copying "+entry.Rel+" failed: "+err.Error())
			failure.Copied = append([]string{}, copied...)
			return copied, overwritten, failure
		}
		copied = append(copied, entry.Rel)
		if existed {
			overwritten = append(overwritten, entry.Rel)
		}
	}
	return copied, overwritten, nil
}

func sameWorkspaceIdentity(a, b string) bool {
	resolvedA, errA := filepath.EvalSymlinks(a)
	resolvedB, errB := filepath.EvalSymlinks(b)
	if errA != nil || errB != nil {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(resolvedA), filepath.Clean(resolvedB))
	}
	return filepath.Clean(resolvedA) == filepath.Clean(resolvedB)
}

func pathsOverlap(a, b string) bool {
	resolvedA, errA := filepath.EvalSymlinks(a)
	resolvedB, errB := filepath.EvalSymlinks(b)
	if errA != nil || errB != nil {
		return false
	}
	cleanA, cleanB := filepath.Clean(resolvedA), filepath.Clean(resolvedB)
	if runtime.GOOS == "windows" {
		cleanA, cleanB = strings.ToLower(cleanA), strings.ToLower(cleanB)
	}
	within := func(child, parent string) bool {
		relative, err := filepath.Rel(parent, child)
		return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
	}
	return within(cleanA, cleanB) || within(cleanB, cleanA)
}

// promoteOverwriteSet holds the names the caller agreed to replace. They are only compared with the
// names found in the temporary folder, so none of them is ever used as a path.
func promoteOverwriteSet(values []string) map[string]bool {
	out := map[string]bool{}
	for _, value := range values {
		out[value] = true
		out[strings.ReplaceAll(value, "\\", "/")] = true
	}
	return out
}

func samePromoteEntries(before, after []promoteEntry) bool {
	return slices.EqualFunc(before, after, func(a, b promoteEntry) bool {
		return a.Rel == b.Rel && a.IsDir == b.IsDir && a.Size == b.Size && a.ModTime.Equal(b.ModTime)
	})
}

func PromoteTemporarySession(ctx context.Context, st *session.Store, tempRoot, sessionID string, req PromoteRequest) (PromoteResponse, error) {
	response := PromoteResponse{SessionID: sessionID, DryRun: req.DryRun, Files: []string{}, Conflicts: []string{}}
	sess, err := st.GetSession(ctx, sessionID)
	if err != nil {
		return response, promoteFail(http.StatusNotFound, "not found", "no session "+sessionID)
	}
	temporary, err := st.IsTemporarySession(ctx, sessionID)
	if err != nil {
		return response, promoteFail(http.StatusInternalServerError, "promote failed", err.Error())
	}
	if !temporary {
		return response, promoteFail(http.StatusConflict, "not temporary", "only temporary threads can be moved to a project")
	}
	trashed, err := st.IsTrashed(ctx, sessionID)
	if err != nil {
		return response, promoteFail(http.StatusInternalServerError, "promote failed", err.Error())
	}
	if trashed {
		return response, promoteFail(http.StatusConflict, "thread is in the trash", "restore the thread before moving it to a project")
	}
	active, err := st.HasActiveRun(ctx, sessionID)
	if err != nil {
		return response, promoteFail(http.StatusInternalServerError, "promote failed", err.Error())
	}
	if active {
		return response, promoteFail(http.StatusConflict, "run active", "stop the active run before moving the thread to a project")
	}
	projectPath := strings.TrimSpace(req.ProjectPath)
	if projectPath == "" {
		return response, promoteFail(http.StatusBadRequest, "invalid request", "projectPath is required")
	}
	project, err := st.GetProject(ctx, projectPath)
	if err != nil {
		return response, promoteFail(http.StatusNotFound, "project unavailable", "the selected project is not registered")
	}
	response.ProjectPath = project.Path
	destinationInfo, err := os.Lstat(project.Path)
	if errors.Is(err, os.ErrNotExist) {
		return response, promoteFail(http.StatusConflict, "project unavailable", "the project folder does not exist")
	}
	if err != nil {
		return response, promoteFail(http.StatusInternalServerError, "promote failed", err.Error())
	}
	if destinationInfo.Mode()&os.ModeSymlink != 0 || !destinationInfo.IsDir() {
		return response, promoteFail(http.StatusConflict, "project unavailable", "the project folder is not a directory")
	}
	sourceDir, err := temporaryWorkspaceDir(tempRoot, sessionID)
	if err != nil {
		return response, err
	}
	if !sameWorkspaceIdentity(sess.CWD, sourceDir) {
		return response, promoteFail(http.StatusConflict, "temporary workspace", "the temporary workspace no longer matches this thread")
	}
	if pathsOverlap(sourceDir, project.Path) {
		return response, promoteFail(http.StatusConflict, "project unavailable", "the project folder and the temporary folder must not overlap")
	}
	plan, err := buildPromotePlan(sourceDir, project.Path)
	if err != nil {
		return response, err
	}
	response.Files = plan.Files
	response.Conflicts = plan.Conflicts
	response.DestinationHasGit = plan.DestinationHasGit
	if req.DryRun {
		return response, nil
	}
	overwrite := promoteOverwriteSet(req.Overwrite)
	for _, conflict := range plan.Conflicts {
		if !overwrite[conflict] {
			failure := promoteFail(http.StatusConflict, "file exists", "the destination already has a file: "+conflict)
			failure.Copied = []string{}
			return response, failure
		}
	}
	// Re-check the source right before copying so a changed conflict set is caught.
	copied, overwritten, err := copyPromoteFiles(sourceDir, project.Path, plan, overwrite)
	if err != nil {
		return response, err
	}
	// The folder is removed below, so nothing may have been written to it since it was listed.
	if now, err := scanPromoteSource(sourceDir); err != nil || !samePromoteEntries(plan.Entries, now) {
		failure := promoteFail(http.StatusConflict, "files changed", "files in the temporary folder changed while they were copied; the thread was not moved, try again")
		failure.Copied = copied
		return response, failure
	}
	if err := st.PromoteTemporarySession(ctx, sessionID, project.Path); err != nil {
		failure := promoteFail(http.StatusInternalServerError, "promote failed", err.Error())
		var running *session.RunActiveError
		if errors.Is(err, session.ErrNotTemporarySession) {
			failure.Status = http.StatusConflict
			failure.Code = "not temporary"
		} else if errors.As(err, &running) {
			failure = promoteFail(http.StatusConflict, "run active", "a run started while the files were copied; the thread was not moved, stop the run and try again")
		}
		failure.Copied = copied
		return response, failure
	}
	response.Copied = copied
	response.Overwritten = overwritten
	response.Conflicts = []string{}
	if err := removeTemporaryWorkspace(tempRoot, sessionID); err != nil {
		response.CleanupWarning = "the temporary folder could not be removed: " + err.Error()
	}
	return response, nil
}

func (s *server) handleSessionPromote(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	id := r.PathValue("id")
	for _, sessionID := range s.live.Active() {
		if sessionID == id {
			writeProblem(w, http.StatusConflict, "run active", "stop the active run before moving the thread to a project")
			return
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req PromoteRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
		return
	}
	response, err := PromoteTemporarySession(r.Context(), s.st, s.tempWorkspaceRoot, id, req)
	if err != nil {
		var failure *PromoteFailure
		if errors.As(err, &failure) {
			body := map[string]any{"title": failure.Code, "detail": failure.Detail, "status": failure.Status}
			if failure.Copied != nil {
				body["copied"] = failure.Copied
			}
			writeJSON(w, failure.Status, body)
			return
		}
		writeProblem(w, http.StatusInternalServerError, "promote failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, response)
}
