package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/checkpoint"
)

const (
	filesTreeMaxEntries   = 2000
	filesTreeMaxDepth     = 5
	filesTreeDefaultDepth = 1
	filesInlineMaxBytes   = 2 << 20
	filesInlineMaxBody    = filesInlineMaxBytes*4 + (64 << 10)
)

var filesTreeExcluded = map[string]bool{
	".git":         true,
	".createcode":  true,
	"node_modules": true,
}

type filesTreeEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Type  string `json:"type"`
	Size  int64  `json:"size"`
	Mtime string `json:"mtime"`
}

type filesTreeResponse struct {
	Items     []filesTreeEntry `json:"items"`
	Truncated bool             `json:"truncated"`
}

type filesContentResponse struct {
	Path        string `json:"path"`
	Content     string `json:"content"`
	ETag        string `json:"etag"`
	ContentHash string `json:"content_hash"`
	Size        int64  `json:"size"`
}

type filesInlineEditRequest struct {
	Content  *string `json:"content"`
	BaseETag string  `json:"base_etag"`
}

type filesInlineEditResponse struct {
	Path        string `json:"path"`
	Bytes       int    `json:"bytes"`
	ETag        string `json:"etag"`
	ContentHash string `json:"content_hash"`
}

// cleanWorkspaceRel normalizes a workspace-relative path and rejects absolute
// paths and traversal. allowRoot permits "." for directory listings.
func cleanWorkspaceRel(rel string, allowRoot bool) (string, bool) {
	rel = strings.TrimSpace(rel)
	if rel == "" {
		if allowRoot {
			return ".", true
		}
		return "", false
	}
	if filepath.IsAbs(rel) || filepath.VolumeName(rel) != "" {
		return "", false
	}
	clean := filepath.Clean(rel)
	if clean == "." {
		if allowRoot {
			return ".", true
		}
		return "", false
	}
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", false
	}
	return clean, true
}

func fileETag(data []byte) string {
	return `"` + hashToken(string(data)) + `"`
}

func parseFilesTreeDepth(raw string) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return filesTreeDefaultDepth
	}
	depth, err := strconv.Atoi(raw)
	if err != nil || depth < 1 {
		return filesTreeDefaultDepth
	}
	if depth > filesTreeMaxDepth {
		return filesTreeMaxDepth
	}
	return depth
}

// handleFilesTree lists a workspace directory tree. It only returns regular
// files and directories, excludes VCS/tooling directories, and caps the result
// at filesTreeMaxEntries.
func (s *server) handleFilesTree(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	rootPath := workspaceRoot(r)
	if !s.requireWorkspaceSession(w, r, rootPath, r.URL.Query().Get("sessionID")) {
		return
	}
	rel, ok := cleanWorkspaceRel(r.URL.Query().Get("path"), true)
	if !ok {
		writeProblem(w, http.StatusBadRequest, "invalid path", "path must be a relative path inside the workspace")
		return
	}
	workspace, err := os.OpenRoot(rootPath)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "workspace unavailable", "workspace directory could not be opened")
		return
	}
	defer workspace.Close()
	dir, err := workspace.Open(rel)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "directory unavailable", "no such directory")
		return
	}
	defer dir.Close()
	info, err := dir.Stat()
	if err != nil || !info.IsDir() {
		writeProblem(w, http.StatusBadRequest, "not a directory", "select a directory")
		return
	}

	depth := parseFilesTreeDepth(r.URL.Query().Get("depth"))
	items := make([]filesTreeEntry, 0)
	truncated := false
	add := func(entry filesTreeEntry) bool {
		if len(items) >= filesTreeMaxEntries {
			truncated = true
			return false
		}
		items = append(items, entry)
		return true
	}

	var walk func(current *os.File, relDir string, level int)
	walk = func(current *os.File, relDir string, level int) {
		entries, err := current.ReadDir(-1)
		if err != nil {
			return
		}
		sort.Slice(entries, func(i, j int) bool {
			left, right := entries[i], entries[j]
			if left.IsDir() != right.IsDir() {
				return left.IsDir()
			}
			return strings.ToLower(left.Name()) < strings.ToLower(right.Name())
		})
		for _, entry := range entries {
			if filesTreeExcluded[entry.Name()] {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				continue
			}
			childRel := path.Join(filepath.ToSlash(relDir), entry.Name())
			item := filesTreeEntry{
				Name:  entry.Name(),
				Path:  childRel,
				Size:  info.Size(),
				Mtime: info.ModTime().UTC().Format(time.RFC3339Nano),
			}
			switch {
			case info.IsDir():
				item.Type = "dir"
				item.Size = 0
			case info.Mode().IsRegular():
				item.Type = "file"
			default:
				continue
			}
			if !add(item) {
				return
			}
			if item.Type != "dir" || level >= depth {
				continue
			}
			child, err := workspace.Open(childRel)
			if err != nil {
				continue
			}
			walk(child, childRel, level+1)
			child.Close()
			if truncated {
				return
			}
		}
	}
	walk(dir, rel, 1)
	writeJSON(w, http.StatusOK, filesTreeResponse{Items: items, Truncated: truncated})
}

// handleFilesContent reads or inline-edits one workspace file. Writes require
// base_etag (or If-Match, which wins when both are present) and fail with 409
// plus the current etag/hash when the file changed. Inline edits intentionally
// do not run the agent auto-format hook.
func (s *server) handleFilesContent(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.readFilesContent(w, r)
	case http.MethodPut:
		s.writeFilesContent(w, r)
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or PUT")
	}
}

func (s *server) readFilesContent(w http.ResponseWriter, r *http.Request) {
	rootPath := workspaceRoot(r)
	if !s.requireWorkspaceSession(w, r, rootPath, r.URL.Query().Get("sessionID")) {
		return
	}
	rel, ok := cleanWorkspaceRel(r.URL.Query().Get("path"), false)
	if !ok {
		writeProblem(w, http.StatusBadRequest, "invalid path", "path must be a relative file path inside the workspace")
		return
	}
	workspace, err := os.OpenRoot(rootPath)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "workspace unavailable", "workspace directory could not be opened")
		return
	}
	defer workspace.Close()
	data, err := workspace.ReadFile(rel)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "not found", "no such file")
		return
	}
	if !s.authorizeBackupRead(w, r, data) {
		return
	}
	etag := fileETag(data)
	w.Header().Set("ETag", etag)
	writeJSON(w, http.StatusOK, filesContentResponse{
		Path:        filepath.ToSlash(rel),
		Content:     string(data),
		ETag:        etag,
		ContentHash: hashToken(string(data)),
		Size:        int64(len(data)),
	})
}

func (s *server) writeFilesContent(w http.ResponseWriter, r *http.Request) {
	rootPath := workspaceRoot(r)
	if !s.requireWorkspaceSession(w, r, rootPath, r.URL.Query().Get("sessionID")) {
		return
	}
	rel, ok := cleanWorkspaceRel(r.URL.Query().Get("path"), false)
	if !ok {
		writeProblem(w, http.StatusBadRequest, "invalid path", "path must be a relative file path inside the workspace")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, filesInlineMaxBody)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeProblem(w, http.StatusRequestEntityTooLarge, "file too large", "inline edits are limited to 2 MiB")
			return
		}
		writeProblem(w, http.StatusBadRequest, "read failed", "request body could not be read")
		return
	}
	var body filesInlineEditRequest
	if err := json.Unmarshal(raw, &body); err != nil || body.Content == nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "content and base_etag are required")
		return
	}
	if len(*body.Content) > filesInlineMaxBytes {
		writeProblem(w, http.StatusRequestEntityTooLarge, "file too large", "inline edits are limited to 2 MiB")
		return
	}
	data := []byte(*body.Content)
	if strings.ContainsRune(*body.Content, '\x00') {
		writeProblem(w, http.StatusBadRequest, "binary content", "inline edits reject binary files (NUL byte found)")
		return
	}

	validator := strings.TrimSpace(r.Header.Get("If-Match"))
	if validator == "" {
		validator = strings.TrimSpace(body.BaseETag)
	}
	if validator == "" {
		writeProblem(w, http.StatusPreconditionRequired, "precondition required", "base_etag or If-Match is required for inline edits")
		return
	}

	workspace, err := os.OpenRoot(rootPath)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "workspace unavailable", "workspace directory could not be opened")
		return
	}
	defer workspace.Close()

	s.fileMu.Lock()
	defer s.fileMu.Unlock()

	current, readErr := workspace.ReadFile(rel)
	exists := readErr == nil
	if !exists {
		if info, statErr := workspace.Stat(rel); statErr == nil && info.IsDir() {
			writeProblem(w, http.StatusBadRequest, "not a file", "select a file inside the workspace")
			return
		}
	}
	if validator != "*" {
		if !exists || (validator != fileETag(current) && validator != hashToken(string(current))) {
			writeFilesConflict(w, current, exists)
			return
		}
	}
	if err := workspace.MkdirAll(filepath.Dir(rel), 0o755); err != nil {
		writeProblem(w, http.StatusInternalServerError, "write failed", err.Error())
		return
	}
	if err := writeWorkspaceFile(workspace, rel, data); err != nil {
		writeProblem(w, http.StatusInternalServerError, "write failed", err.Error())
		return
	}
	// Keep the previous content (and the new content, within the same 1 MiB
	// limit) so the "back to the AI's proposal" action can restore the user's
	// edit later. Failure to record history must not fail the successful write.
	sessionID := strings.TrimSpace(r.URL.Query().Get("sessionID"))
	if sessionID == "" {
		sessionID = "files"
	}
	if cp, cpErr := checkpoint.New(s.st.DB()); cpErr == nil {
		if id, saveErr := cp.SaveOpAtRootID(r.Context(), sessionID, rootPath, filepath.ToSlash(rel), exists, current, "", "write", checkpoint.OriginUser); saveErr == nil {
			_ = cp.SetAfter(r.Context(), id, true, data)
		}
	}
	etag := fileETag(data)
	w.Header().Set("ETag", etag)
	writeJSON(w, http.StatusOK, filesInlineEditResponse{
		Path:        filepath.ToSlash(rel),
		Bytes:       len(data),
		ETag:        etag,
		ContentHash: hashToken(string(data)),
	})
}

func writeFilesConflict(w http.ResponseWriter, current []byte, exists bool) {
	etag, hash := "", ""
	if exists {
		etag = fileETag(current)
		hash = hashToken(string(current))
	}
	body := problemBody(w, http.StatusConflict, "conflict", "base_etag does not match the current file")
	body["current_etag"] = etag
	body["current_content_hash"] = hash
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(http.StatusConflict)
	_ = json.NewEncoder(w).Encode(body)
}
