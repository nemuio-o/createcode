package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	serveShutdownDefault = 15 * time.Second
	serveShutdownMin     = 1 * time.Second
	serveShutdownMax     = 120 * time.Second
)

// serveShutdownTimeout is the graceful-stop deadline, from
// CREATECODE_SHUTDOWN_TIMEOUT seconds (default 15), clamped to 1..120 seconds.
func serveShutdownTimeout() time.Duration {
	raw := strings.TrimSpace(os.Getenv("CREATECODE_SHUTDOWN_TIMEOUT"))
	if raw == "" {
		return serveShutdownDefault
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return serveShutdownDefault
	}
	if n < 1 {
		return serveShutdownMin
	}
	if n > 120 {
		return serveShutdownMax
	}
	return time.Duration(n) * time.Second
}

func clampServeShutdownTimeout(d time.Duration) time.Duration {
	if d < serveShutdownMin {
		return serveShutdownMin
	}
	if d > serveShutdownMax {
		return serveShutdownMax
	}
	return d
}

// shutdownable is the part of http.Server used by shutdownServe; tests inject a
// fake to count Shutdown and Close calls.
type shutdownable interface {
	Shutdown(context.Context) error
	Close() error
}

// shutdownServe drains the server within timeout, then force-closes it when the
// deadline expires. Close is only called on that fallback path, so a completed
// Shutdown is never followed by a second Close. Errors are logged, not returned:
// a graceful stop request must still exit 0.
func shutdownServe(ctx context.Context, srv shutdownable, timeout time.Duration, stderr io.Writer) {
	timeout = clampServeShutdownTimeout(timeout)
	shutdownCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	err := srv.Shutdown(shutdownCtx)
	if err == nil {
		return
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		if cerr := srv.Close(); cerr != nil && !errors.Is(cerr, http.ErrServerClosed) {
			fmt.Fprintf(stderr, "shutdown close: %v\n", cerr)
		}
		fmt.Fprintf(stderr, "shutdown forced after %ds\n", int(timeout/time.Second))
		return
	}
	fmt.Fprintf(stderr, "shutdown: %v\n", err)
}

// (s *server).shutdown stops accepting HTTP requests, cancels server-owned
// background work, and waits up to timeout for async runs, queue drains, and
// scheduler/watch workers. It returns an error when that work does not stop in
// time; callers must not treat that failure as proof the database is quiescent.
func (s *server) shutdown(ctx context.Context, srv shutdownable, timeout time.Duration, stderr io.Writer) error {
	timeout = clampServeShutdownTimeout(timeout)
	shutdownServe(ctx, srv, timeout, stderr)

	s.triggerWatchMu.Lock()
	s.triggerWatchClose = true
	for _, watcher := range s.triggerWatchers {
		watcher.cancel()
	}
	s.triggerWatchMu.Unlock()

	if s.cancelBackground != nil {
		s.cancelBackground()
	}
	waitCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if err := s.waitForBackground(waitCtx); err != nil {
		fmt.Fprintf(stderr, "background work did not drain: %v\n", err)
		return err
	}
	return nil
}

func (s *server) waitForBackground(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		s.asyncRuns.Wait()
		s.queueDrains.Wait()
		s.backgroundWorkers.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
