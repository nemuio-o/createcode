package server

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type workspaceEntry struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	Directory bool   `json:"directory"`
}

func (s *server) handleFSTree(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, 405, "method not allowed", "use GET")
		return
	}
	rootPath := workspaceRoot(r)
	if r.URL.Query().Get("home") == "1" {
		if strings.TrimSpace(r.URL.Query().Get("cwd")) != "" {
			writeProblem(w, 400, "ambiguous folder root", "omit cwd when requesting the connected server home")
			return
		}
		var err error
		rootPath, err = os.UserHomeDir()
		if err != nil || strings.TrimSpace(rootPath) == "" {
			writeProblem(w, 400, "home directory unavailable", "the server user's home directory could not be resolved")
			return
		}
	}
	if !s.requireWorkspaceSession(w, r, rootPath, r.URL.Query().Get("sessionID")) {
		return
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		writeProblem(w, 400, "workspace unavailable", "workspace directory could not be opened")
		return
	}
	defer root.Close()
	path := r.URL.Query().Get("path")
	if path == "" {
		path = "."
	}
	if filepath.IsAbs(path) || strings.Contains(path, "\\") && filepath.Separator != '\\' {
		writeProblem(w, 400, "invalid path", "use a workspace-relative path")
		return
	}
	dir, err := root.Open(path)
	if err != nil {
		writeProblem(w, 400, "directory unavailable", "directory must remain inside the workspace")
		return
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		writeProblem(w, 400, "not a directory", "select a directory")
		return
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir() != entries[j].IsDir() {
			return entries[i].IsDir()
		}
		return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name())
	})
	list := make([]workspaceEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.Name() == ".git" || entry.Name() == "node_modules" {
			continue
		}
		child := filepath.Join(path, entry.Name())
		info, err := root.Stat(child)
		if err != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
			continue
		}
		list = append(list, workspaceEntry{Path: filepath.ToSlash(child), Name: entry.Name(), Directory: info.IsDir()})
	}
	limit := parseLimit(r.URL.Query().Get("limit"), 100, 500)
	offset := decodeCursor(r.URL.Query().Get("cursor"))
	if offset > len(list) {
		offset = len(list)
	}
	end := min(offset+limit, len(list))
	response := pageResponse(list[offset:end], limit, offset, end-offset)
	response["rootPath"] = filepath.Clean(rootPath)
	writeJSON(w, 200, response)
}

func writeWorkspaceFile(root *os.Root, path string, data []byte) error {
	temporary := filepath.Join(filepath.Dir(path), ".cc-save-"+newRequestID())
	mode := os.FileMode(0o644)
	if info, err := root.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	f, err := root.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	defer root.Remove(temporary)
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return root.Rename(temporary, path)
}
