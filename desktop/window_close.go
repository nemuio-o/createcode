package main

import (
	"strconv"
	"sync"
)

const (
	closeModeQuit = "quit"
	closeModeTray = "tray"
)

type closeAction int

const (
	closeQuit closeAction = iota

	closeHide

	closeAsk
)

func decideClose(mode string, activeRuns int, confirmed bool) closeAction {
	if mode == closeModeTray {
		return closeHide
	}
	if activeRuns > 0 && !confirmed {
		return closeAsk
	}
	return closeQuit
}

type windowState struct {
	mu         sync.Mutex
	mode       string
	activeRuns int
	confirmed  bool
}

func newWindowState() *windowState { return &windowState{mode: closeModeQuit} }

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
