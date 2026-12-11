package server

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/nemuio-o/createcode/internal/provider"
)

const (
	maxUploadBytes      = 25 << 20
	uploadsDirRel       = ".createcode/uploads"
	uploadsGitignoreRel = ".createcode/uploads/.gitignore"
)

var uploadReservedNames = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true,
	"COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true,
	"LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

// decodeUploadName percent-decodes X-Filename and validates the result as a
// plain base name.
func decodeUploadName(raw string) (string, error) {
	name, err := url.PathUnescape(raw)
	if err != nil {
		return "", errors.New("X-Filename is not valid percent-encoded UTF-8")
	}
	if err := validateUploadName(name); err != nil {
		return "", err
	}
	return name, nil
}

// validateUploadName accepts one safe file name. It rejects path separators,
// control and formatting runes (including the RTL override U+202E), leading or
// trailing spaces and dots, Windows reserved device names, and names longer
// than 128 bytes.
func validateUploadName(name string) error {
	if name == "" {
		return errors.New("file name is required")
	}
	if name == "." || name == ".." {
		return errors.New("file name is not a valid base name")
	}
	if len(name) > 128 {
		return errors.New("file name must be at most 128 bytes")
	}
	if strings.ContainsAny(name, `/\:`) {
		return errors.New("file name must not contain path separators or a colon")
	}
	if name[0] == ' ' || name[0] == '.' || name[len(name)-1] == ' ' || name[len(name)-1] == '.' {
		return errors.New("file name must not start or end with a space or dot")
	}
	for _, r := range name {
		if r == '\u202e' || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return errors.New("file name must not contain control or formatting characters")
		}
	}
	base := name
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	if uploadReservedNames[strings.ToUpper(base)] {
		return errors.New("file name is a reserved Windows device name")
	}
	return nil
}

// handleUploads stores raw request bytes in the session workspace at
// .createcode/uploads/<unixms>-<8 hex>-<name>.
func (s *server) handleUploads(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	// Session records carry no per-subject owner check on lookup, so writing
	// into a session's workspace is limited to admin callers, matching
	// /api/v1/attachments. Web sessions minted for the operator hold admin.
	if !s.requireAdmin(w, r) {
		return
	}
	sessionID := strings.TrimSpace(r.URL.Query().Get("sessionID"))
	if sessionID == "" {
		writeProblem(w, http.StatusBadRequest, "sessionID required", "uploads require a ?sessionID= query parameter")
		return
	}
	name, err := decodeUploadName(r.Header.Get("X-Filename"))
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid file name", err.Error())
		return
	}
	if r.ContentLength > maxUploadBytes {
		writeProblem(w, http.StatusRequestEntityTooLarge, "file too large", "uploads are limited to 25 MiB")
		return
	}

	if s.st == nil {
		writeProblem(w, http.StatusInternalServerError, "sessions unavailable", "the session store is not configured")
		return
	}
	sess, sessErr := s.st.GetSession(r.Context(), sessionID)
	if sessErr != nil || sess == nil {
		writeProblem(w, http.StatusNotFound, "session not found", "the session does not exist")
		return
	}
	rootPath := sess.CWD
	if strings.TrimSpace(rootPath) == "" {
		rootPath = workspaceRoot(r)
	}
	if !s.requireWorkspaceSession(w, r, rootPath, sessionID) {
		return
	}

	root, err := os.OpenRoot(rootPath)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "workspace unavailable", "workspace directory could not be opened")
		return
	}
	defer root.Close()
	if err := ensureUploadsDir(root); err != nil {
		writeProblem(w, http.StatusBadRequest, "uploads unavailable", "the uploads directory could not be prepared safely")
		return
	}

	rel := fmt.Sprintf("%s/%d-%s-%s", uploadsDirRel, time.Now().UnixMilli(), randomHex(4), name)
	file, err := root.OpenFile(rel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		writeProblem(w, http.StatusConflict, "upload rejected", "the upload could not be created; choose another name")
		return
	}
	head := &uploadHead{}
	body := http.MaxBytesReader(w, r.Body, maxUploadBytes)
	written, copyErr := io.Copy(io.MultiWriter(file, head), body)
	if copyErr == nil {
		copyErr = file.Close()
	} else {
		_ = file.Close()
	}
	if copyErr != nil {
		_ = root.Remove(rel)
		var tooLarge *http.MaxBytesError
		if errors.As(copyErr, &tooLarge) {
			writeProblem(w, http.StatusRequestEntityTooLarge, "file too large", "uploads are limited to 25 MiB")
			return
		}
		writeProblem(w, http.StatusBadRequest, "upload interrupted", "the uploaded file could not be stored completely")
		return
	}
	if written == 0 {
		_ = root.Remove(rel)
		writeProblem(w, http.StatusBadRequest, "empty file", "the uploaded file is empty")
		return
	}

	mediaType := http.DetectContentType(head.buf)
	if i := strings.IndexByte(mediaType, ';'); i >= 0 {
		mediaType = mediaType[:i]
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"path":      rel,
		"bytes":     written,
		"mediaType": mediaType,
		"image":     provider.AllowedImageType(mediaType),
	})
}

// uploadHead captures the first bytes written so the media type can be detected
// without reopening the file.
type uploadHead struct {
	buf []byte
}

func (h *uploadHead) Write(p []byte) (int, error) {
	if len(h.buf) < 512 {
		remaining := 512 - len(h.buf)
		if remaining > len(p) {
			remaining = len(p)
		}
		h.buf = append(h.buf, p[:remaining]...)
	}
	return len(p), nil
}

func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return strings.Repeat("0", n*2)
	}
	return hex.EncodeToString(buf)
}

// ensureUploadsDir creates .createcode/uploads and its .gitignore, refusing any
// existing path component that is a symlink or not a directory.
func ensureUploadsDir(root *os.Root) error {
	for _, dir := range []string{".createcode", uploadsDirRel} {
		info, err := root.Lstat(dir)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return errors.New("uploads path is a symlink")
			}
			if !info.IsDir() {
				return errors.New("uploads path is not a directory")
			}
			continue
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := root.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	if _, err := root.Lstat(uploadsGitignoreRel); errors.Is(err, os.ErrNotExist) {
		file, err := root.OpenFile(uploadsGitignoreRel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(file, "*\n"); err != nil {
			_ = file.Close()
			return err
		}
		return file.Close()
	} else if err != nil {
		return err
	}
	return nil
}
