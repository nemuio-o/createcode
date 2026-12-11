package terminal

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

type shortWriteProcess struct{ writes int }

func (p *shortWriteProcess) Read([]byte) (int, error) { return 0, io.EOF }
func (p *shortWriteProcess) Write([]byte) (int, error) {
	p.writes++
	return 1, nil
}
func (*shortWriteProcess) Resize(int, int) error { return nil }
func (*shortWriteProcess) Close() error          { return nil }
func (*shortWriteProcess) Wait() (int, error)    { return 0, nil }

func TestInputAndSizeBoundaries(t *testing.T) {
	m := NewManager()
	defer m.Close()
	if _, err := m.Create(context.Background(), t.TempDir(), "", 1, 1); err == nil {
		t.Fatal("invalid size accepted")
	}
	if err := m.Input("missing", strings.Repeat("a", 16385)); err == nil {
		t.Fatal("oversize input accepted")
	}
	if _, ok := m.Get("missing"); ok {
		t.Fatal("missing terminal exists")
	}
}

func TestInputRejectsShortWriteWithoutRetry(t *testing.T) {
	m := NewManager()
	p := &shortWriteProcess{}
	ready := make(chan struct{})
	close(ready)
	e := &entry{
		state:   Terminal{ID: "short-write", Status: "running"},
		process: p,
		ready:   ready,
	}
	m.entries[e.state.ID] = e
	err := m.Input(e.state.ID, "command\r")
	if !errors.Is(err, ErrInputOutcomeUnknown) {
		t.Fatalf("Input error = %v, want ErrInputOutcomeUnknown", err)
	}
	if p.writes != 1 {
		t.Fatalf("Write calls = %d, want one attempt without command retry", p.writes)
	}
}
