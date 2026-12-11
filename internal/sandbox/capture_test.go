package sandbox

import (
	"errors"
	"io"
	"strings"
	"testing"
)

type failingReader struct {
	err error
}

func (r failingReader) Read([]byte) (int, error) { return 0, r.err }
func (r failingReader) Close() error             { return nil }

func TestCaptureReportsReadError(t *testing.T) {
	want := errors.New("capture failed")
	capture := startCapture(failingReader{err: want})
	_, _, _, err := capture.finish(0)
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
}

func TestCaptureBoundsAndDrainsOutput(t *testing.T) {
	capture := startCapture(io.NopCloser(strings.NewReader(strings.Repeat("x", maxCaptureBytes+4096))))
	got, truncated, incomplete, err := capture.finish(0)
	if err != nil {
		t.Fatalf("finish: %v", err)
	}
	if incomplete {
		t.Fatal("capture unexpectedly incomplete")
	}
	if !truncated {
		t.Fatal("capture was not marked truncated")
	}
	if len(got) != maxCaptureBytes {
		t.Fatalf("captured %d bytes, want %d", len(got), maxCaptureBytes)
	}
}
