package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// validProjectFolderName reports whether name is a single folder name.
func validProjectFolderName(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || strings.Contains(name, "..") {
		return false
	}
	if strings.ContainsAny(name, `/\:*?"<>|`) || strings.ContainsRune(name, 0) {
		return false
	}
	return filepath.Base(name) == name && !strings.HasPrefix(name, ".")
}

// handleProjectNew creates a folder under an existing parent in the user's home
// and registers it as a project. Body {"parent": "...", "name": "...", "git": bool}.
func (s *server) handleProjectNew(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !s.requireAdmin(w, r) || !requireIdempotencyKey(w, r) {
		return
	}
	var body struct {
		Parent string `json:"parent"`
		Name   string `json:"name"`
		Git    bool   `json:"git"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
		return
	}
	parent := strings.TrimSpace(body.Parent)
	name := strings.TrimSpace(body.Name)
	if parent == "" || !filepath.IsAbs(parent) {
		writeProblem(w, http.StatusBadRequest, "invalid parent", "parent must be an absolute folder path")
		return
	}
	if !validProjectFolderName(name) {
		writeProblem(w, http.StatusBadRequest, "invalid name", "name must be a single folder name (no path separators or ..)")
		return
	}
	info, err := os.Stat(parent)
	if err != nil || !info.IsDir() {
		writeProblem(w, http.StatusBadRequest, "invalid parent", "the parent folder does not exist")
		return
	}
	if !withinHome(parent) {
		writeProblem(w, http.StatusBadRequest, "invalid parent", "the parent folder must be inside the user's home folder")
		return
	}
	target := filepath.Join(filepath.Clean(parent), name)
	if _, err := os.Lstat(target); err == nil {
		writeProblem(w, http.StatusConflict, "already exists", "a file or folder with that name already exists")
		return
	} else if !os.IsNotExist(err) {
		writeProblem(w, http.StatusBadRequest, "invalid parent", "the target path could not be checked")
		return
	}
	if err := os.Mkdir(target, 0o755); err != nil {
		writeProblem(w, http.StatusInternalServerError, "create failed", "the folder could not be created")
		return
	}
	gitDone := false
	if body.Git {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "git", "init")
		cmd.Dir = target
		if out, err := cmd.CombinedOutput(); err != nil {
			writeProblem(w, http.StatusInternalServerError, "git init failed", "git init did not succeed: "+strings.TrimSpace(string(out)))
			return
		}
		gitDone = true
	}
	if s.st != nil {
		if err := s.st.UpsertProject(r.Context(), target, name); err != nil {
			writeProblem(w, http.StatusInternalServerError, "register failed", "the project could not be registered")
			return
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{"path": target, "name": name, "git": gitDone})
}

// projectMarkers are the files or folders that make a folder look like a project.
var projectMarkers = []string{".git", "package.json", "go.mod", "pyproject.toml", "Cargo.toml"}

type scannedProject struct {
	Path    string   `json:"path"`
	Name    string   `json:"name"`
	Markers []string `json:"markers"`
}

// projectMarkerKind returns the markers present in dir.
func projectMarkerKind(dir string) []string {
	var found []string
	for _, marker := range projectMarkers {
		if _, err := os.Lstat(filepath.Join(dir, marker)); err == nil {
			found = append(found, marker)
		}
	}
	return found
}

// handleProjectScan lists project-looking folders under ?root= up to depth 2.
// The root must sit inside the user's home folder.
func (s *server) handleProjectScan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	root := strings.TrimSpace(r.URL.Query().Get("root"))
	if root == "" {
		root = homeDir()
	}
	if root == "" || !filepath.IsAbs(root) {
		writeProblem(w, http.StatusBadRequest, "invalid root", "root must be an absolute folder path")
		return
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		writeProblem(w, http.StatusBadRequest, "invalid root", "the root folder does not exist")
		return
	}
	if !withinHome(root) {
		writeProblem(w, http.StatusBadRequest, "invalid root", "the root folder must be inside the user's home folder")
		return
	}
	items := scanProjectFolders(root, 2)
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "root": filepath.Clean(root)})
}

// scanProjectFolders walks root and returns folders with a project marker at
// depth 1..maxDepth. Build and dependency folders are skipped.
func scanProjectFolders(root string, maxDepth int) []scannedProject {
	items := []scannedProject{}
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			name := entry.Name()
			if name == "node_modules" || name == "vendor" || name == "dist" || name == "build" || strings.HasPrefix(name, ".") {
				continue
			}
			child := filepath.Join(dir, name)
			if markers := projectMarkerKind(child); len(markers) > 0 {
				items = append(items, scannedProject{Path: child, Name: name, Markers: markers})
			}
			if depth < maxDepth {
				walk(child, depth+1)
			}
		}
	}
	walk(root, 1)
	sort.Slice(items, func(i, j int) bool {
		return strings.ToLower(items[i].Path) < strings.ToLower(items[j].Path)
	})
	return items
}
