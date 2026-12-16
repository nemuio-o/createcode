package searxng

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeRuntime struct {
	mu    sync.Mutex
	calls []string
	fail  string
}

func (f *fakeRuntime) run(_ context.Context, name string, args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	line := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, line)
	if f.fail != "" && args[0] == f.fail {
		return "", errors.New("runtime says no")
	}
	if args[0] == "inspect" && strings.Contains(line, "HostPort") {
		return "8899\n", nil
	}
	return "true\n", nil
}

func (f *fakeRuntime) joined() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.calls, "\n")
}

func newFake(t *testing.T, fail string) (*Manager, *fakeRuntime) {
	t.Helper()
	fake := &fakeRuntime{fail: fail}
	m := New(filepath.Join(t.TempDir(), "searxng"))
	m.run = fake.run
	m.lookPath = func(name string) (string, error) {
		if name == "docker" {
			return name, nil
		}
		return "", errors.New("missing")
	}
	m.verify = func(context.Context, string) error { return nil }
	return m, fake
}

func waitIdle(t *testing.T, m *Manager) Status {
	t.Helper()
	for range 200 {
		if status := m.Status(context.Background()); status.State != "working" {
			return status
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("setup did not finish")
	return Status{}
}

func TestSetupStartsALoopbackInstanceWithJSONAndSavesItsAddress(t *testing.T) {
	m, fake := newFake(t, "")
	saved := make(chan string, 1)
	if err := m.Setup(context.Background(), func(base string) error { saved <- base; return nil }); err != nil {
		t.Fatal(err)
	}
	if status := waitIdle(t, m); status.State != "idle" || !status.Managed || !status.Running {
		t.Fatalf("status = %+v", status)
	}
	base := <-saved
	if !strings.HasPrefix(base, "http://127.0.0.1:") {
		t.Fatalf("saved address = %q", base)
	}
	calls := fake.joined()
	for _, want := range []string{"docker pull " + Image, "--name createcode-searxng", "-p " + strings.TrimPrefix(base, "http://") + ":8080"} {
		if !strings.Contains(calls, want) {
			t.Errorf("calls lack %q:\n%s", want, calls)
		}
	}
	body, err := os.ReadFile(filepath.Join(m.dir, "settings.yml"))
	if err != nil || !strings.Contains(string(body), "- json") || strings.Contains(string(body), "ultrasecretkey") {
		t.Fatalf("settings.yml = %q, %v", body, err)
	}
}

func TestSetupFailureIsReportedAndSavesNothing(t *testing.T) {
	for _, step := range []string{"pull", "run"} {
		m, _ := newFake(t, step)
		if err := m.Setup(context.Background(), func(string) error { t.Error("address saved after a failure"); return nil }); err != nil {
			t.Fatal(err)
		}
		if status := waitIdle(t, m); status.State != "failed" || !strings.Contains(status.Error, "runtime says no") {
			t.Fatalf("%s: status = %+v", step, status)
		}
	}
}

func TestSetupThatNeverAnswersIsRemoved(t *testing.T) {
	m, fake := newFake(t, "")
	m.verify = func(context.Context, string) error { return errors.New("HTTP 500") }
	if err := m.Setup(context.Background(), func(string) error { t.Error("address saved"); return nil }); err != nil {
		t.Fatal(err)
	}
	if status := waitIdle(t, m); status.State != "failed" {
		t.Fatalf("status = %+v", status)
	}
	if calls := fake.joined(); strings.LastIndex(calls, "docker rm -f "+containerName) < strings.Index(calls, "docker run") {
		t.Fatalf("container left behind:\n%s", calls)
	}
}

func TestSetupNeedsARunningRuntime(t *testing.T) {
	m, fake := newFake(t, "ps")
	m.platform = "unsupported/none"
	if err := m.Setup(context.Background(), nil); !errors.Is(err, ErrNoRuntime) {
		t.Fatalf("stopped runtime: %v", err)
	}
	if strings.Contains(fake.joined(), "pull") {
		t.Fatal("downloaded without a runtime")
	}
	m.lookPath = func(string) (string, error) { return "", errors.New("missing") }
	if status := m.Status(context.Background()); status.Runtime != "" || status.RuntimeReady {
		t.Fatalf("status = %+v", status)
	}
}

func TestOnlyOneSetupRuns(t *testing.T) {
	m, _ := newFake(t, "")
	release := make(chan struct{})
	m.verify = func(context.Context, string) error { <-release; return nil }
	if err := m.Setup(context.Background(), func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := m.Setup(context.Background(), nil); !errors.Is(err, ErrBusy) {
		t.Fatalf("second setup: %v", err)
	}
	close(release)
	waitIdle(t, m)
}

func TestRemoveReturnsTheAddressItHad(t *testing.T) {
	m, fake := newFake(t, "")
	base, err := m.Remove(context.Background())
	if err != nil || base != "http://127.0.0.1:8899" {
		t.Fatalf("Remove = %q, %v", base, err)
	}
	if !strings.Contains(fake.joined(), "docker rm -f "+containerName) {
		t.Fatal("container was not removed")
	}
}
