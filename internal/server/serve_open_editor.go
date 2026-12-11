package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/config"
)

// editorLaunch runs the configured editor. Tests replace it so no real editor
// is started.
type editorLaunch func(argv []string, dir string) error

// handleOpenInEditor opens a file (or folder) inside the session workspace or a
// registered project in the configured editor. Body {"path": "...", "line": N}.
func (s *server) handleOpenInEditor(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	var body struct {
		Path string `json:"path"`
		Line int    `json:"line"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
		return
	}
	raw := strings.TrimSpace(body.Path)
	if raw == "" {
		writeProblem(w, http.StatusBadRequest, "invalid body", "path is required")
		return
	}
	if body.Line < 0 {
		writeProblem(w, http.StatusBadRequest, "invalid line", "line must be zero or greater")
		return
	}
	cwd := workspaceRoot(r)
	roots := s.projectRoots(cwd)
	target, status, detail := resolveEditorPath(raw, roots)
	if status != 0 {
		writeProblem(w, status, "cannot open path", detail)
		return
	}

	command := strings.TrimSpace(editorCommandFor(cwd))
	if command == "" {
		command = "code"
	}
	argv, err := splitEditorCommand(command)
	if err != nil {
		writeProblem(w, http.StatusConflict, "editor unavailable", "the configured editor command could not be parsed")
		return
	}
	if !vscodeLike(argv[0]) {
		argv = append(argv, target)
	} else if body.Line > 0 {
		if !hasGotoFlag(argv) {
			argv = append(argv, "-g")
		}
		argv = append(argv, fmt.Sprintf("%s:%d", target, body.Line))
	} else {
		argv = append(argv, target)
	}

	launch := s.editorRun
	if launch == nil {
		launch = startEditor
	}
	if err := launch(argv, cwd); err != nil {
		writeProblem(w, http.StatusConflict, "editor unavailable", "the editor could not be started")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": target, "line": body.Line})
}

// editorCommandFor reads the configured editor command for a workspace.
func editorCommandFor(cwd string) string {
	s, err := config.SettingsFor(cwd)
	if err != nil {
		return ""
	}
	return s.EditorCommand
}

// resolveEditorPath classifies a path against the roots. status is 0 on success.
func resolveEditorPath(raw string, roots []string) (string, int, string) {
	if hasParentTraversal(raw) {
		return "", http.StatusBadRequest, "path must not contain .."
	}
	candidate := raw
	if !filepath.IsAbs(candidate) {
		candidate = joinFirstExistingRoot(candidate, roots)
	}
	abs, err := filepath.Abs(candidate)
	if err != nil {
		return "", http.StatusBadRequest, "the path could not be resolved"
	}
	if !lexicallyInsideAny(abs, roots) {
		return "", http.StatusBadRequest, "the path is outside the allowed folders"
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", http.StatusNotFound, "no file or folder at that path"
		}
		return "", http.StatusBadRequest, "the path could not be resolved"
	}
	if !resolvedInsideAny(resolved, roots) {
		return "", http.StatusBadRequest, "the path escapes the allowed folders"
	}
	info, err := os.Stat(resolved)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", http.StatusNotFound, "no file or folder at that path"
		}
		return "", http.StatusBadRequest, "the path could not be read"
	}
	if !info.Mode().IsRegular() && !info.IsDir() {
		return "", http.StatusBadRequest, "the path is not a file or folder"
	}
	return resolved, 0, ""
}

func joinFirstExistingRoot(rel string, roots []string) string {
	for _, root := range roots {
		if root != "" {
			return filepath.Join(root, rel)
		}
	}
	return rel
}

func lexicallyInsideAny(abs string, roots []string) bool {
	for _, root := range roots {
		if root != "" && pathWithin(filepath.Clean(root), abs) {
			return true
		}
	}
	return false
}

func resolvedInsideAny(resolved string, roots []string) bool {
	for _, root := range roots {
		if root == "" {
			continue
		}
		realRoot, err := filepath.EvalSymlinks(filepath.Clean(root))
		if err != nil {
			continue
		}
		if pathWithin(realRoot, resolved) {
			return true
		}
	}
	return false
}

// splitEditorCommand splits a command line into arguments, honouring single and
// double quotes so a quoted executable path stays one argument. Shell
// metacharacters are rejected when the setting is saved.
func splitEditorCommand(command string) ([]string, error) {
	var args []string
	var buf strings.Builder
	var quote rune
	inArg := false
	for _, r := range command {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
				continue
			}
			buf.WriteRune(r)
		case r == '"' || r == '\'':
			quote = r
			inArg = true
		case r == ' ' || r == '\t':
			if inArg || buf.Len() > 0 {
				args = append(args, buf.String())
				buf.Reset()
				inArg = false
			}
		default:
			buf.WriteRune(r)
			inArg = true
		}
	}
	if quote != 0 {
		return nil, errors.New("unterminated quote in editor command")
	}
	if inArg || buf.Len() > 0 {
		args = append(args, buf.String())
	}
	if len(args) == 0 || strings.TrimSpace(args[0]) == "" {
		return nil, errors.New("empty editor command")
	}
	return args, nil
}

// hasGotoFlag reports whether the editor command already carries -g/--goto.
func hasGotoFlag(argv []string) bool {
	for _, arg := range argv[1:] {
		if arg == "-g" || arg == "--goto" {
			return true
		}
	}
	return false
}

// vscodeLike reports whether an editor accepts "-g path:line".
func vscodeLike(executable string) bool {
	base := strings.ToLower(filepath.Base(executable))
	base = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(base, ".exe"), ".cmd"), ".bat")
	switch base {
	case "code", "code-insiders", "codium", "codium-insiders":
		return true
	}
	return strings.Contains(base, "code")
}

// startEditor starts argv without a shell and reaps it in the background. A
// launch error is returned immediately; editors that stay open do not block the
// request.
func startEditor(argv []string, dir string) error {
	if len(argv) == 0 {
		return errors.New("empty command")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	if dir != "" {
		cmd.Dir = dir
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return err
	}
	go func() {
		_ = cmd.Wait()
		cancel()
	}()
	return nil
}
