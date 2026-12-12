package run

import (
	"context"
	"sync"
)

type Limiter struct {
	mu         sync.Mutex
	globalMax  int
	sessionMax int
	global     int
	sessions   map[string]int
	notify     chan struct{}
}

func NewLimiter(globalMax, sessionMax int) *Limiter {
	return &Limiter{globalMax: globalMax, sessionMax: sessionMax, sessions: map[string]int{}}
}

func (l *Limiter) Acquire(ctx context.Context, sessionID string) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if l == nil {
		return func() {}, nil
	}
	for {
		l.mu.Lock()
		if l.canAcquireLocked(sessionID) {
			l.takeLocked(sessionID)
			l.mu.Unlock()
			return l.release(sessionID), nil
		}
		if l.notify == nil {
			l.notify = make(chan struct{})
		}
		ch := l.notify
		l.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func (l *Limiter) TryAcquire(sessionID string) (func(), bool) {
	if l == nil {
		return func() {}, true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.canAcquireLocked(sessionID) {
		return nil, false
	}
	l.takeLocked(sessionID)
	return l.release(sessionID), true
}

func (l *Limiter) Active(sessionID string) (global, session int) {
	if l == nil {
		return 0, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.global, l.sessions[sessionID]
}

func (l *Limiter) canAcquireLocked(sessionID string) bool {
	if l.globalMax > 0 && l.global >= l.globalMax {
		return false
	}
	if l.sessionMax > 0 && sessionID != "" && l.sessions[sessionID] >= l.sessionMax {
		return false
	}
	return true
}

func (l *Limiter) takeLocked(sessionID string) {
	l.global++
	if sessionID != "" {
		l.sessions[sessionID]++
	}
}

func (l *Limiter) release(sessionID string) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			if l.global > 0 {
				l.global--
			}
			if sessionID != "" {
				if n := l.sessions[sessionID]; n <= 1 {
					delete(l.sessions, sessionID)
				} else {
					l.sessions[sessionID] = n - 1
				}
			}

			if l.notify != nil {
				close(l.notify)
			}
			l.notify = make(chan struct{})
		})
	}
}
