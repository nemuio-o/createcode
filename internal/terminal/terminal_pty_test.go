package terminal

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"
)

func inputNewline() string {
	if runtime.GOOS == "windows" {
		return "\r"
	}
	return "\n"
}

func waitUntil(t *testing.T, timeout time.Duration, condition func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return condition()
}

func TestTerminalEchoesMarker(t *testing.T) {
	m := NewManager()
	defer m.Close()
	state, err := m.Create(context.Background(), t.TempDir(), "", 100, 30)
	if err != nil {
		t.Fatal(err)
	}
	marker := fmt.Sprintf("CC_MARK_%d", time.Now().UnixNano())
	if err := m.Input(state.ID, "echo "+marker+inputNewline()); err != nil {
		t.Fatal(err)
	}
	if !waitUntil(t, 15*time.Second, func() bool {
		current, ok := m.Get(state.ID)
		return ok && strings.Contains(current.Output, marker)
	}) {
		current, _ := m.Get(state.ID)
		t.Fatalf("marker %q not observed in output: %q", marker, current.Output)
	}
}

func TestTerminalResizeUpdatesState(t *testing.T) {
	m := NewManager()
	defer m.Close()
	state, err := m.Create(context.Background(), t.TempDir(), "", 100, 30)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Resize(state.ID, 120, 40); err != nil {
		t.Fatal(err)
	}
	current, ok := m.Get(state.ID)
	if !ok {
		t.Fatal("terminal disappeared after resize")
	}
	if current.Cols != 120 || current.Rows != 40 {
		t.Fatalf("size = %dx%d, want 120x40", current.Cols, current.Rows)
	}
}

func TestTerminalExitCode(t *testing.T) {
	m := NewManager()
	defer m.Close()
	state, err := m.Create(context.Background(), t.TempDir(), "", 100, 30)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Input(state.ID, "exit 3"+inputNewline()); err != nil {
		t.Fatal(err)
	}
	var exited Terminal
	if !waitUntil(t, 15*time.Second, func() bool {
		current, ok := m.Get(state.ID)
		exited = current
		return ok && current.Status == "exited" && current.ExitCode != nil
	}) {
		t.Fatalf("terminal did not exit: status=%q exitCode=%v", exited.Status, exited.ExitCode)
	}
	if *exited.ExitCode != 3 {
		t.Fatalf("exit code = %d, want 3", *exited.ExitCode)
	}
}

func TestTerminalStopAndClose(t *testing.T) {
	m := NewManager()
	state, err := m.Create(context.Background(), t.TempDir(), "", 100, 30)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Stop(state.ID); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if err := m.Resize(state.ID, 120, 40); err == nil {
		t.Fatal("resize after stop succeeded")
	}
	if err := m.Stop(state.ID); err != nil {
		t.Fatalf("second stop: %v", err)
	}
	if err := m.Close(); err != nil {
		t.Fatalf("manager close: %v", err)
	}
}

func TestTerminalProcessesDoNotLeak(t *testing.T) {
	baseline := runtime.NumGoroutine()
	m := NewManager()
	for i := 0; i < 5; i++ {
		state, err := m.Create(context.Background(), t.TempDir(), "", 80, 24)
		if err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
		if err := m.Stop(state.ID); err != nil {
			t.Fatalf("stop %d: %v", i, err)
		}
	}
	if err := m.Close(); err != nil {
		t.Fatalf("manager close: %v", err)
	}
	if !waitUntil(t, 5*time.Second, func() bool {
		return runtime.NumGoroutine() <= baseline+2
	}) {
		t.Fatalf("goroutines = %d, baseline = %d", runtime.NumGoroutine(), baseline)
	}
}
