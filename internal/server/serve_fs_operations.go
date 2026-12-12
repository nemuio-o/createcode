package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type fsOperationRequest struct {
	Action  string `json:"action"`
	Path    string `json:"path"`
	NewPath string `json:"new_path,omitempty"`
}

func (s *server) handleFSOperations(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	rootPath := workspaceRoot(r)
	if !s.requireWorkspaceSession(w, r, rootPath, r.URL.Query().Get("sessionID")) {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var request fsOperationRequest
	if err := decoder.Decode(&request); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeProblem(w, http.StatusRequestEntityTooLarge, "body too large", "file operation requests must be at most 16 KiB")
			return
		}
		writeProblem(w, http.StatusBadRequest, "invalid body", "provide a supported file operation and workspace-relative path")
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeProblem(w, http.StatusBadRequest, "invalid body", "provide one JSON object")
		return
	}

	path, ok := cleanWorkspaceRel(request.Path, false)
	if !ok || protectedFSOperationPath(path) {
		writeProblem(w, http.StatusBadRequest, "invalid path", "path must be a relative path in a visible workspace directory")
		return
	}
	var newPath string
	if request.Action == "rename-file" {
		newPath, ok = cleanWorkspaceRel(request.NewPath, false)
		if !ok || protectedFSOperationPath(newPath) {
			writeProblem(w, http.StatusBadRequest, "invalid path", "new_path must be a relative path in a visible workspace directory")
			return
		}
		if sameWorkspacePath(path, newPath) {
			writeProblem(w, http.StatusBadRequest, "same path", "choose a different name")
			return
		}
	} else if strings.TrimSpace(request.NewPath) != "" {
		writeProblem(w, http.StatusBadRequest, "unexpected path", "new_path is only valid for rename")
		return
	}

	root, err := os.OpenRoot(rootPath)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "workspace unavailable", "workspace directory could not be opened")
		return
	}
	defer root.Close()

	s.fileMu.Lock()
	defer s.fileMu.Unlock()

	switch request.Action {
	case "create-file":
		if err := ensureFSOperationParents(root, path); err != nil {
			writeProblem(w, http.StatusBadRequest, "create failed", "the parent path must contain only existing directories inside the workspace")
			return
		}
		file, err := root.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			if errors.Is(err, os.ErrExist) {
				writeProblem(w, http.StatusConflict, "path exists", "a file or folder already exists at that path")
				return
			}
			writeProblem(w, http.StatusBadRequest, "create failed", "the file could not be created; check that its parent folder exists")
			return
		}
		if err := file.Close(); err != nil {
			writeProblem(w, http.StatusInternalServerError, "create incomplete", "the file was created but could not be closed cleanly; refresh the file tree before retrying")
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"action": request.Action, "path": filepath.ToSlash(path)})
	case "create-folder":
		if err := ensureFSOperationParents(root, path); err != nil {
			writeProblem(w, http.StatusBadRequest, "create failed", "the parent path must contain only existing directories inside the workspace")
			return
		}
		if err := root.Mkdir(path, 0o755); err != nil {
			if errors.Is(err, os.ErrExist) {
				writeProblem(w, http.StatusConflict, "path exists", "a file or folder already exists at that path")
				return
			}
			writeProblem(w, http.StatusBadRequest, "create failed", "the folder could not be created; check that its parent folder exists")
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"action": request.Action, "path": filepath.ToSlash(path)})
	case "rename-file":
		if err := ensureFSOperationParents(root, path); err != nil {
			writeProblem(w, http.StatusBadRequest, "rename failed", "the source parent must contain only existing directories inside the workspace")
			return
		}
		if err := ensureFSOperationParents(root, newPath); err != nil {
			writeProblem(w, http.StatusBadRequest, "rename failed", "the destination parent must contain only existing directories inside the workspace")
			return
		}
		info, err := root.Lstat(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				writeProblem(w, http.StatusNotFound, "source not found", "the file to rename no longer exists; refresh the file tree before retrying")
				return
			}
			writeProblem(w, http.StatusBadRequest, "rename failed", "the source file is not available inside the workspace")
			return
		}
		if !info.Mode().IsRegular() {
			writeProblem(w, http.StatusBadRequest, "not a regular file", "only regular files can be renamed with this operation")
			return
		}
		if _, err := root.Lstat(newPath); err == nil {
			writeProblem(w, http.StatusConflict, "path exists", "the destination already exists; no item was replaced")
			return
		} else if !errors.Is(err, os.ErrNotExist) {
			writeProblem(w, http.StatusBadRequest, "rename failed", "the destination is not available inside the workspace")
			return
		}
		if err := root.Link(path, newPath); err != nil {
			if errors.Is(err, os.ErrExist) {
				writeProblem(w, http.StatusConflict, "path exists", "the destination already exists; no item was replaced")
				return
			}
			writeProblem(w, http.StatusBadRequest, "rename failed", "the file could not be renamed on this filesystem; refresh the file tree before retrying")
			return
		}
		if err := root.Remove(path); err != nil {
			if cleanupErr := root.Remove(newPath); cleanupErr != nil {
				writeProblem(w, http.StatusInternalServerError, "rename incomplete", "both paths may exist; refresh the file tree before retrying")
				return
			}
			writeProblem(w, http.StatusInternalServerError, "rename incomplete", "the source file remains; refresh the file tree before retrying")
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"action": request.Action, "path": filepath.ToSlash(path), "new_path": filepath.ToSlash(newPath)})
	default:
		writeProblem(w, http.StatusBadRequest, "unsupported operation", "action must be create-file, create-folder, or rename-file")
	}
}

func ensureFSOperationParents(root *os.Root, path string) error {
	parent := filepath.Dir(filepath.Clean(path))
	if parent == "." {
		return nil
	}
	current := "."
	for _, component := range strings.Split(parent, string(filepath.Separator)) {
		current = filepath.Join(current, component)
		info, err := root.Lstat(current)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return errors.New("parent component is not a real directory")
		}
	}
	return nil
}

func protectedFSOperationPath(path string) bool {
	for _, component := range strings.Split(filepath.ToSlash(path), "/") {
		normalized := strings.TrimRight(component, " .")
		if normalized == "" || normalized != component || strings.ContainsAny(component, "<>\"|?*:\x00\r\n\t") {
			return true
		}
		if strings.EqualFold(normalized, ".git") || strings.EqualFold(normalized, ".createcode") || strings.EqualFold(normalized, "node_modules") {
			return true
		}
		base := strings.SplitN(normalized, ".", 2)[0]
		for _, device := range []string{"CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9"} {
			if strings.EqualFold(base, device) {
				return true
			}
		}
	}
	return false
}
func sameWorkspacePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if os.PathSeparator == '\\' {
		return strings.EqualFold(a, b)
	}
	return a == b
}
