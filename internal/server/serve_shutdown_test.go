package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/run"
)

type fakeShutdownServer struct {
	shutdownErr  error
	shutdownCall atomic.Int32
	closeCall    atomic.Int32
}

func (f *fakeShutdownServer) Shutdown(context.Context) error {
	f.shutdownCall.Add(1)
	return f.shutdownErr
}

func (f *fakeShutdownServer) Close() error {
	f.closeCall.Add(1)
	return nil
}

func TestServeShutdownTimeoutFromEnv(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want time.Duration
	}{
		{name: "default", raw: "", want: 15 * time.Second},
		{name: "seconds", raw: "7", want: 7 * time.Second},
		{name: "zero clamps up", raw: "0", want: 1 * time.Second},
		{name: "negative clamps up", raw: "-4", want: 1 * time.Second},
		{name: "too large clamps down", raw: "500", want: 120 * time.Second},
		{name: "invalid falls back", raw: "soon", want: 15 * time.Second},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CREATECODE_SHUTDOWN_TIMEOUT", tc.raw)
			if got := serveShutdownTimeout(); got != tc.want {
				t.Fatalf("serveShutdownTimeout(%q) = %s, want %s", tc.raw, got, tc.want)
			}
		})
	}
}

func TestShutdownServeCompletesWithoutClose(t *testing.T) {
	fake := &fakeShutdownServer{}
	var stderr bytes.Buffer

	shutdownServe(context.Background(), fake, 5*time.Second, &stderr)

	if got := fake.shutdownCall.Load(); got != 1 {
		t.Fatalf("Shutdown calls = %d, want 1", got)
	}
	if got := fake.closeCall.Load(); got != 0 {
		t.Fatalf("Close calls = %d, want 0 after a clean Shutdown", got)
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty", stderr.String())
	}
}

func TestShutdownServeForcedClosesOnce(t *testing.T) {
	fake := &fakeShutdownServer{shutdownErr: context.DeadlineExceeded}
	var stderr bytes.Buffer

	shutdownServe(context.Background(), fake, 2*time.Second, &stderr)

	if got := fake.shutdownCall.Load(); got != 1 {
		t.Fatalf("Shutdown calls = %d, want 1", got)
	}
	if got := fake.closeCall.Load(); got != 1 {
		t.Fatalf("Close calls = %d, want exactly 1 after a timed-out Shutdown", got)
	}
	if got := strings.TrimSpace(stderr.String()); got != "shutdown forced after 2s" {
		t.Fatalf("stderr = %q, want forced-shutdown line", got)
	}
}

func TestShutdownServeLogsOtherErrorsWithoutClose(t *testing.T) {
	fake := &fakeShutdownServer{shutdownErr: errors.New("listener busy")}
	var stderr bytes.Buffer

	shutdownServe(context.Background(), fake, 2*time.Second, &stderr)

	if got := fake.closeCall.Load(); got != 0 {
		t.Fatalf("Close calls = %d, want 0 for a non-deadline error", got)
	}
	if got := stderr.String(); !strings.Contains(got, "listener busy") {
		t.Fatalf("stderr = %q, want the Shutdown error", got)
	}
}

func TestShutdownServeDrainsActiveHandler(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var startOnce, releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })

	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		startOnce.Do(func() { close(started) })
		<-release
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok")
	})}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	requestDone := make(chan error, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String())
		if err != nil {
			requestDone <- err
			return
		}
		_, err = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		requestDone <- err
	}()

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("handler did not start")
	}

	var stderr bytes.Buffer
	shutdownDone := make(chan struct{})
	go func() {
		shutdownServe(context.Background(), srv, 5*time.Second, &stderr)
		close(shutdownDone)
	}()

	select {
	case <-shutdownDone:
		t.Fatal("shutdown returned while the handler was still running")
	case <-time.After(200 * time.Millisecond):
	}
	releaseOnce.Do(func() { close(release) })

	select {
	case <-shutdownDone:
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown did not return after the handler drained")
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty for a graceful drain", stderr.String())
	}
	if err := <-requestDone; err != nil {
		t.Fatalf("client request failed: %v", err)
	}
	select {
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			t.Fatalf("Serve returned %v, want ErrServerClosed", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return after shutdown")
	}
}

func TestShutdownServeForcesCloseWhenHandlerHangs(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var startOnce, releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })

	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		startOnce.Do(func() { close(started) })
		<-release
		w.WriteHeader(http.StatusOK)
	})}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	requestDone := make(chan struct{})
	client := &http.Client{Timeout: 10 * time.Second}
	go func() {
		resp, err := client.Get("http://" + ln.Addr().String())
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
		close(requestDone)
	}()

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("handler did not start")
	}

	var stderr bytes.Buffer
	began := time.Now()
	shutdownServe(context.Background(), srv, 2*time.Second, &stderr)
	elapsed := time.Since(began)
	releaseOnce.Do(func() { close(release) })

	if elapsed < 1500*time.Millisecond {
		t.Fatalf("shutdown returned after %s, before the 2s deadline", elapsed)
	}
	if elapsed > 10*time.Second {
		t.Fatalf("shutdown returned after %s, well past the 2s deadline", elapsed)
	}
	if got := strings.TrimSpace(stderr.String()); got != "shutdown forced after 2s" {
		t.Fatalf("stderr = %q, want forced-shutdown line", got)
	}

	select {
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			t.Fatalf("Serve returned %v, want ErrServerClosed", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return after forced close")
	}
	select {
	case <-requestDone:
	case <-time.After(5 * time.Second):
		t.Fatal("client request did not finish after forced close")
	}
}

func TestServerShutdownCancelsAndDrainsAsyncRuns(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	started := make(chan struct{})
	s.runFn = func(ctx context.Context, _ *run.LiveRegistry, _ *agentRegistry, _, _, _, _ string) (string, string, error) {
		close(started)
		<-ctx.Done()
		return "", "", ctx.Err()
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := postIdem(t, ts.URL+"/api/v1/prompt", `{"prompt":"shutdown","async":true}`)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		resp.Body.Close()
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted || out["runID"] == "" {
		t.Fatalf("async prompt response status=%d body=%+v", resp.StatusCode, out)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("async run did not start")
	}

	var stderr bytes.Buffer
	if err := s.shutdown(context.Background(), ts.Config, time.Second, &stderr); err != nil {
		t.Fatalf("shutdown did not drain: %v; stderr=%q", err, stderr.String())
	}
	got, err := s.ledger.GetRun(context.Background(), out["runID"])
	if err != nil || got == nil || got.Status != run.StatusCancelled {
		t.Fatalf("shutdown Run=%+v err=%v; want cancelled", got, err)
	}
	if active := s.live.Active(); len(active) != 0 {
		t.Fatalf("live Runs remain after shutdown: %+v", active)
	}
}

func TestServerShutdownReportsAsyncRunsThatMissTheDeadline(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	defer releaseOnce.Do(func() { close(release) })
	s.runFn = func(context.Context, *run.LiveRegistry, *agentRegistry, string, string, string, string) (string, string, error) {
		close(started)
		<-release
		return "ses_1", "completed after shutdown timeout", nil
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := postIdem(t, ts.URL+"/api/v1/prompt", `{"prompt":"uncooperative shutdown","async":true}`)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		resp.Body.Close()
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted || out["runID"] == "" {
		t.Fatalf("async prompt response status=%d body=%+v", resp.StatusCode, out)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("async run did not start")
	}

	var stderr bytes.Buffer
	err = s.shutdown(context.Background(), ts.Config, time.Second, &stderr)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("shutdown error = %v, want deadline exceeded; stderr=%q", err, stderr.String())
	}
	releaseOnce.Do(func() { close(release) })
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.waitAsyncRuns(ctx); err != nil {
		t.Fatalf("test Run did not finish after release: %v", err)
	}
}
