package main

import (
	"strconv"
	"sync"
)

// Closing the window either quits CreateCode (the default) or hides it to the
// system tray. The frontend owns the setting and the inline confirmation; it
// reports both through the "createcode:window-state" event, and this file
// decides what a close request does.

const (
	closeModeQuit = "quit"
	closeModeTray = "tray"
)

type closeAction int

const (
	// closeQuit lets the window close, which quits the app.
	closeQuit closeAction = iota
	// closeHide hides the window and keeps the app in the tray.
	closeHide
	// closeAsk keeps the window open and asks the frontend to confirm,
	// because a Run is still active and quitting would stop it.
	closeAsk
)

// decideClose returns what a window close request should do.
func decideClose(mode string, activeRuns int, confirmed bool) closeAction {
	if mode == closeModeTray {
		return closeHide
	}
	if activeRuns > 0 && !confirmed {
		return closeAsk
	}
	return closeQuit
}

// windowState is the latest close setting and Run count from the frontend.
type windowState struct {
	mu         sync.Mutex
	mode       string
	activeRuns int
	confirmed  bool
}

func newWindowState() *windowState { return &windowState{mode: closeModeQuit} }

// update applies a "createcode:window-state" payload. Unknown modes fall back
// to quitting so a bad value never leaves an invisible app running.
func (s *windowState) update(fields map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if mode, ok := fields["closeMode"].(string); ok {
		if mode == closeModeTray {
			s.mode = closeModeTray
		} else {
			s.mode = closeModeQuit
		}
	}
	switch runs := fields["activeRuns"].(type) {
	case float64:
		s.activeRuns = int(runs)
	case int:
		s.activeRuns = runs
	case string:
		if n, err := strconv.Atoi(runs); err == nil {
			s.activeRuns = n
		}
	}
	if s.activeRuns < 0 {
		s.activeRuns = 0
	}
}

// confirmQuit records that the user chose to quit despite an active Run.
func (s *windowState) confirmQuit() {
	s.mu.Lock()
	s.confirmed = true
	s.mu.Unlock()
}

func (s *windowState) decide() closeAction {
	s.mu.Lock()
	defer s.mu.Unlock()
	return decideClose(s.mode, s.activeRuns, s.confirmed)
}

// decideQuit is decide for an explicit Quit from the tray menu, which quits
// even in tray mode once nothing is running or the user has confirmed.
func (s *windowState) decideQuit() closeAction {
	s.mu.Lock()
	defer s.mu.Unlock()
	return decideClose(closeModeQuit, s.activeRuns, s.confirmed)
}

func (s *windowState) trayMode() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mode == closeModeTray
}
