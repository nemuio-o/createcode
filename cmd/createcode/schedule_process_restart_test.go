package main

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/schedule"
	"github.com/nemuio-o/createcode/internal/session"
	_ "modernc.org/sqlite"
)

const scheduleRestartHelperEnv = "CREATECODE_TEST_SCHEDULE_RESTART_HELPER"

// TestScheduleProcessRestartHelperProcess runs the real scheduler against a
// disposable DB. In the first process, the synthetic provider deliberately
// withholds its response so the parent can kill the worker mid-execution.
func TestScheduleProcessRestartHelperProcess(t *testing.T) {
	if os.Getenv(scheduleRestartHelperEnv) != "1" {
		t.Skip("helper process")
	}
	if os.Getenv("CREATECODE_TEST_SCHEDULE_RESTART_BLOCK") == "1" {
		_, _ = runDueSchedules(context.Background())
		return
	}
	n, err := runDueSchedules(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("restarted scheduler ran %d schedules; want no replay", n)
	}
}

func TestScheduleUnknownOutcomeSurvivesHardProcessRestartWithoutReplay(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "schedule-restart.db")
	workspace := filepath.Join(dir, "workspace")
	if err := os.MkdirAll(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	requestSeen := make(chan struct{}, 2)
	releaseProvider := make(chan struct{})
	var providerCalls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		providerCalls.Add(1)
		requestSeen <- struct{}{}
		select {
		case <-r.Context().Done():
		case <-releaseProvider:
		}
	}))
	defer provider.Close()
	defer close(releaseProvider)

	store, err := openScheduleRestartStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	sch, err := schedule.New(store.DB())
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	itemID, err := sch.Add(context.Background(), schedule.Item{
		Cwd: workspace, Prompt: "synthetic restart test", Mode: "plan",
		RunAt: time.Now().Add(-time.Minute).UnixMilli(),
	})
	_ = store.Close()
	if err != nil {
		t.Fatal(err)
	}

	values := map[string]string{
		scheduleRestartHelperEnv:                 "1",
		"CREATECODE_DB":                          dbPath,
		"CREATECODE_BASE_URL":                    provider.URL + "/v1",
		"CREATECODE_API_KEY":                     "synthetic-test-key",
		"CREATECODE_MODEL":                       "synthetic/test-model",
		"CREATECODE_PROFILE":                     "",
		"CREATECODE_USER_CONFIG":                 filepath.Join(dir, "missing-config"),
		"CREATECODE_RETRIES":                     "0",
		"CREATECODE_COMPACT":                     "0",
		"CREATECODE_TEST_SCHEDULE_RESTART_BLOCK": "1",
	}
	startHelper := func(block bool) *exec.Cmd {
		t.Helper()
		if !block {
			values["CREATECODE_TEST_SCHEDULE_RESTART_BLOCK"] = "0"
		}
		executable, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(executable, "-test.run=^TestScheduleProcessRestartHelperProcess$")
		cmd.Env = operationRestartHelperEnv(os.Environ(), values)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		return cmd
	}

	first := startHelper(true)
	select {
	case <-requestSeen:
	case <-time.After(15 * time.Second):
		_ = first.Process.Kill()
		_ = first.Wait()
		t.Fatal("first scheduler process did not reach the synthetic provider")
	}

	state, err := readScheduleRestartState(dbPath, itemID)
	if err != nil || state != "running" {
		_ = first.Process.Kill()
		_ = first.Wait()
		t.Fatalf("schedule state before hard kill = %q, err=%v; want running", state, err)
	}
	if err := first.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = first.Wait()

	// Age the durable lease to cross the production 90-second stale threshold
	// without making the test sleep. The claim and restart are still separate OS
	// processes using the real scheduler code and the same SQLite file.
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`UPDATE schedules SET claimed_at=? WHERE id=?`, time.Now().Add(-(scheduledPromptClaimLease + time.Second)).UnixMilli(), itemID)
	_ = db.Close()
	if err != nil {
		t.Fatal(err)
	}

	second := startHelper(false)
	if err := second.Wait(); err != nil {
		t.Fatalf("restarted scheduler failed: %v", err)
	}
	state, err = readScheduleRestartState(dbPath, itemID)
	if err != nil || state != "interrupted_unknown" {
		t.Fatalf("schedule state after hard restart = %q, err=%v; want interrupted_unknown", state, err)
	}
	if got := providerCalls.Load(); got != 1 {
		t.Fatalf("synthetic provider requests = %d after restart, want exactly the original request", got)
	}
	active, err := readActiveScheduleRestartCount(dbPath)
	if err != nil || active != 1 {
		t.Fatalf("active schedule count after restart = %d, err=%v; want one dismissible unknown outcome", active, err)
	}
}

func openScheduleRestartStore(path string) (*session.Store, error) {
	return session.Open(path)
}

func readScheduleRestartState(path, id string) (string, error) {
	store, err := openScheduleRestartStore(path)
	if err != nil {
		return "", err
	}
	defer store.Close()
	sch, err := schedule.New(store.DB())
	if err != nil {
		return "", err
	}
	item, err := sch.Get(context.Background(), id)
	if err != nil || item == nil {
		return "", err
	}
	return item.Status, nil
}

func readActiveScheduleRestartCount(path string) (int, error) {
	store, err := openScheduleRestartStore(path)
	if err != nil {
		return 0, err
	}
	defer store.Close()
	sch, err := schedule.New(store.DB())
	if err != nil {
		return 0, err
	}
	items, err := sch.List(context.Background(), "active")
	if err != nil {
		return 0, err
	}
	return len(items), nil
}
