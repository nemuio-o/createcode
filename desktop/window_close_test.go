package main

import "testing"

func TestDecideClose(t *testing.T) {
	cases := []struct {
		name      string
		mode      string
		runs      int
		confirmed bool
		want      closeAction
	}{
		{"quit with nothing running", closeModeQuit, 0, false, closeQuit},
		{"quit asks while a Run is active", closeModeQuit, 2, false, closeAsk},
		{"quit after confirmation", closeModeQuit, 1, true, closeQuit},
		{"tray hides even while a Run is active", closeModeTray, 3, false, closeHide},
		{"tray hides when idle", closeModeTray, 0, false, closeHide},
		{"unknown mode behaves like quit", "minimize", 1, false, closeAsk},
	}
	for _, tc := range cases {
		if got := decideClose(tc.mode, tc.runs, tc.confirmed); got != tc.want {
			t.Errorf("%s: decideClose(%q, %d, %v) = %v, want %v", tc.name, tc.mode, tc.runs, tc.confirmed, got, tc.want)
		}
	}
}

func TestWindowStateUpdate(t *testing.T) {
	s := newWindowState()
	if s.decide() != closeQuit {
		t.Fatal("default should quit")
	}
	s.update(map[string]any{"closeMode": "tray", "activeRuns": float64(1)})
	if !s.trayMode() || s.decide() != closeHide {
		t.Fatal("tray mode should hide")
	}
	s.update(map[string]any{"closeMode": "something-else", "activeRuns": "2"})
	if s.trayMode() || s.decide() != closeAsk {
		t.Fatal("unknown mode should fall back to quit and ask while Runs are active")
	}
	s.update(map[string]any{"activeRuns": float64(-4)})
	if s.decide() != closeQuit {
		t.Fatal("negative Run counts should clamp to zero")
	}
	s.update(map[string]any{"activeRuns": float64(1)})
	s.confirmQuit()
	if s.decide() != closeQuit {
		t.Fatal("a confirmed quit should close")
	}
}
