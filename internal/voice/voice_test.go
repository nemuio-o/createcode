package voice

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTranscribe(t *testing.T) {
	var gotModel, gotFile, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/audio/transcriptions" {
			t.Errorf("path = %q", r.URL.Path)
		}
		gotAuth = r.Header.Get("Authorization")
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("multipart: %v", err)
		}
		gotModel = r.FormValue("model")
		f, _, err := r.FormFile("file")
		if err != nil {
			t.Errorf("file: %v", err)
		} else {
			defer f.Close()
			b, _ := io.ReadAll(f)
			gotFile = string(b)
		}
		_, _ = w.Write([]byte(`{"text":"  transcribed hello  "}`))
	}))
	defer srv.Close()

	audio := filepath.Join(t.TempDir(), "clip.wav")
	if err := os.WriteFile(audio, []byte("RIFFfake"), 0o644); err != nil {
		t.Fatal(err)
	}
	text, err := Transcribe(context.Background(), srv.URL, "sk-test", "", audio)
	if err != nil {
		t.Fatalf("Transcribe: %v", err)
	}
	if text != "transcribed hello" {
		t.Fatalf("text = %q", text)
	}
	if gotModel != "whisper-1" {
		t.Fatalf("model = %q, want whisper-1", gotModel)
	}
	if gotFile != "RIFFfake" {
		t.Fatalf("file content = %q", gotFile)
	}
	if gotAuth != "Bearer sk-test" {
		t.Fatalf("auth = %q", gotAuth)
	}

	if _, err := Transcribe(context.Background(), srv.URL, "", "", ""); err == nil {
		t.Fatalf("empty path: err = nil, want error")
	}
	if _, err := Transcribe(context.Background(), "", "", "", audio); err == nil {
		t.Fatalf("empty base URL: err = nil, want error")
	}
}

func TestTranscribeErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("invalid key"))
	}))
	defer srv.Close()
	audio := filepath.Join(t.TempDir(), "clip.wav")
	if err := os.WriteFile(audio, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Transcribe(context.Background(), srv.URL, "k", "m", audio)
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("err = %v, want status 401", err)
	}
}
