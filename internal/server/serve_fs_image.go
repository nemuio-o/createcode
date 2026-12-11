package server

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// maxFSImageBytes caps one image read.
const maxFSImageBytes = 20 << 20

// imageContentTypes maps the accepted extensions to their media type.
var imageContentTypes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".svg":  "image/svg+xml",
}

// svgSandboxCSP stops an uploaded SVG from running script or loading remote
// content when the desktop UI displays it.
const svgSandboxCSP = "default-src 'none'; style-src 'unsafe-inline'; sandbox"

// handleFSImage serves one workspace image (PNG, JPEG, GIF, WebP or SVG) with
// the right Content-Type, confined to the workspace and limited to 20 MB.
func (s *server) handleFSImage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	root := workspaceRoot(r)
	if !s.requireWorkspaceSession(w, r, root, r.URL.Query().Get("sessionID")) {
		return
	}
	rel := strings.TrimSpace(r.URL.Query().Get("path"))
	if rel == "" {
		writeProblem(w, http.StatusBadRequest, "invalid path", "path query parameter required")
		return
	}
	mediaType, ok := imageContentTypes[strings.ToLower(filepath.Ext(rel))]
	if !ok {
		writeProblem(w, http.StatusBadRequest, "invalid image", "only PNG, JPEG, GIF, WebP and SVG images are served")
		return
	}
	full, ok := workspaceFile(root, rel)
	if !ok {
		if _, lexical := safeJoin(root, rel); !lexical {
			writeProblem(w, http.StatusBadRequest, "invalid path", "path must be a relative path inside the workspace")
			return
		}
		if _, resolved := safeWorkspacePath(root, rel, false); !resolved {
			writeProblem(w, http.StatusBadRequest, "invalid path", "path leaves the workspace")
			return
		}
		writeProblem(w, http.StatusNotFound, "not found", "no such image inside the workspace")
		return
	}
	info, err := os.Stat(full)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "not found", "no such image inside the workspace")
		return
	}
	if info.Size() > maxFSImageBytes {
		writeProblem(w, http.StatusRequestEntityTooLarge, "image too large", "images over 20 MB are not served")
		return
	}
	f, err := os.Open(full)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "not found", "no such image inside the workspace")
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", mediaType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	if mediaType == "image/svg+xml" {
		w.Header().Set("Content-Security-Policy", svgSandboxCSP)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, f)
}
