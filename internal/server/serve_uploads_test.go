package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/run"
)

func TestDecodeUploadName(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		want    string
		wantErr bool
	}{
		{name: "plain", raw: "photo.png", want: "photo.png"},
		{name: "encoded space", raw: "my%20file.txt", want: "my file.txt"},
		{name: "single letter", raw: "a", want: "a"},
		{name: "empty", raw: "", wantErr: true},
		{name: "dot", raw: ".", wantErr: true},
		{name: "dot dot", raw: "..", wantErr: true},
		{name: "forward slash", raw: "a%2Fb.png", wantErr: true},
		{name: "backslash", raw: "a%5Cb.png", wantErr: true},
		{name: "colon", raw: "a:b.txt", wantErr: true},
		{name: "nul", raw: "%00name", wantErr: true},
		{name: "newline", raw: "a%0Ab", wantErr: true},
		{name: "rtl override", raw: "%E2%80%AEname", wantErr: true},
		{name: "leading space", raw: "%20name", wantErr: true},
		{name: "trailing space", raw: "name%20", wantErr: true},
		{name: "leading dot", raw: ".hidden", wantErr: true},
		{name: "trailing dot", raw: "name.", wantErr: true},
		{name: "reserved con", raw: "CON", wantErr: true},
		{name: "reserved con extension", raw: "con.txt", wantErr: true},
		{name: "reserved lpt9", raw: "LPT9.log", wantErr: true},
		{name: "reserved nul", raw: "nul", wantErr: true},
		{name: "too long", raw: strings.Repeat("a", 129), wantErr: true},
		{name: "max length", raw: strings.Repeat("a", 128), want: strings.Repeat("a", 128)},
		{name: "invalid percent escape", raw: "%zz", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decodeUploadName(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("name = %q, want %q", got, tc.want)
			}
		})
	}
}

func tinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestUploadWritesFileAndGitignore(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	workspace := t.TempDir()
	sessionID, err := s.st.CreateSession(context.Background(), "upload", workspace, "model")
	if err != nil {
		t.Fatal(err)
	}
	data := tinyPNG(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/uploads?sessionID="+sessionID, bytes.NewReader(data))
	req.Header.Set("X-Filename", url.PathEscape("photo.png"))
	s.handleUploads(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Path      string `json:"path"`
		Bytes     int    `json:"bytes"`
		MediaType string `json:"mediaType"`
		Image     bool   `json:"image"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.Path, ".createcode/uploads/") {
		t.Fatalf("path = %q", out.Path)
	}
	if out.Bytes != len(data) {
		t.Fatalf("bytes = %d, want %d", out.Bytes, len(data))
	}
	if out.MediaType != "image/png" || !out.Image {
		t.Fatalf("mediaType = %q image = %v", out.MediaType, out.Image)
	}
	stored, err := os.ReadFile(filepath.Join(workspace, filepath.FromSlash(out.Path)))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stored, data) {
		t.Fatal("stored bytes differ from the upload")
	}
	ignore, err := os.ReadFile(filepath.Join(workspace, ".createcode", "uploads", ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(ignore)) != "*" {
		t.Fatalf(".gitignore = %q, want *", string(ignore))
	}
}

func TestUploadRejectsOversizeContentLength(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	workspace := t.TempDir()
	sessionID, err := s.st.CreateSession(context.Background(), "upload", workspace, "model")
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/uploads?sessionID="+sessionID, strings.NewReader("x"))
	req.Header.Set("X-Filename", "big.bin")
	req.ContentLength = maxUploadBytes + 1
	rec := httptest.NewRecorder()
	s.handleUploads(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(workspace, ".createcode")); !os.IsNotExist(err) {
		t.Fatalf("uploads directory was created for a rejected upload: %v", err)
	}
}

func TestUploadRequiresSessionID(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/uploads", strings.NewReader("x"))
	req.Header.Set("X-Filename", "a.txt")
	rec := httptest.NewRecorder()
	s.handleUploads(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestUploadThenPromptAcceptsImage(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	workspace := t.TempDir()
	sessionID, err := s.st.CreateSession(context.Background(), "upload", workspace, "model")
	if err != nil {
		t.Fatal(err)
	}
	data := tinyPNG(t)
	uploadRec := httptest.NewRecorder()
	uploadReq := httptest.NewRequest(http.MethodPost, "/api/v1/uploads?sessionID="+sessionID, bytes.NewReader(data))
	uploadReq.Header.Set("X-Filename", url.PathEscape("photo.png"))
	s.handleUploads(uploadRec, uploadReq)
	if uploadRec.Code != http.StatusCreated {
		t.Fatalf("upload status = %d: %s", uploadRec.Code, uploadRec.Body.String())
	}
	var uploaded struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(uploadRec.Body.Bytes(), &uploaded); err != nil {
		t.Fatal(err)
	}

	ran := false
	s.runFn = func(_ context.Context, _ *run.LiveRegistry, _ *agentRegistry, sid, _, _, _ string) (string, string, error) {
		ran = true
		return sid, "ok", nil
	}
	body := fmt.Sprintf(`{"sessionID":%q,"cwd":%q,"prompt":"look","images":[%q],"mode":"ask"}`, sessionID, workspace, uploaded.Path)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/prompt", strings.NewReader(body))
	req.Header.Set("Idempotency-Key", "upload-prompt-1")
	rec := httptest.NewRecorder()
	s.handlePrompt(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("prompt status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if !ran {
		t.Fatal("prompt did not reach the runner")
	}
}
