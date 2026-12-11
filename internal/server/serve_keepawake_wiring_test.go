package server

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/keepawake"
	"github.com/nemuio-o/createcode/internal/run"
)

func TestExecuteKeepsAwakeWhileRunActive(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config")
	writeServeFile(t, configPath, "keep_awake = true\n")
	t.Setenv("CREATECODE_USER_CONFIG", configPath)

	s := newTestServer(t, 2, time.Second)
	var states []bool
	s.keepAwake = keepawake.NewControllerWith(func(active bool) { states = append(states, active) })
	s.runFn = func(context.Context, *run.LiveRegistry, *agentRegistry, string, string, string, string) (string, string, error) {
		if len(states) != 1 || !states[0] {
			t.Errorf("during the run keep-awake states = %v, want [true]", states)
		}
		return "s", "ok", nil
	}
	if _, _, err := s.execute(context.Background(), "s", t.TempDir(), "prompt", "plan"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(states, []bool{true, false}) {
		t.Fatalf("keep-awake states = %v, want [true false]", states)
	}
}

func TestExecuteDoesNotKeepAwakeWhenDisabled(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config")
	writeServeFile(t, configPath, "")
	t.Setenv("CREATECODE_USER_CONFIG", configPath)

	s := newTestServer(t, 2, time.Second)
	var states []bool
	s.keepAwake = keepawake.NewControllerWith(func(active bool) { states = append(states, active) })
	s.runFn = func(context.Context, *run.LiveRegistry, *agentRegistry, string, string, string, string) (string, string, error) {
		return "s", "ok", nil
	}
	if _, _, err := s.execute(context.Background(), "s", t.TempDir(), "prompt", "plan"); err != nil {
		t.Fatal(err)
	}
	if len(states) != 0 {
		t.Fatalf("keep-awake states = %v, want none", states)
	}
}
