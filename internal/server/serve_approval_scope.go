package server

import (
	"sync"

	"github.com/nemuio-o/createcode/internal/session"
)

type approvalSessionScopes struct {
	mu      sync.Mutex
	allowed map[*session.Store]map[string]bool
}

var sessionApprovalScopes = &approvalSessionScopes{allowed: map[*session.Store]map[string]bool{}}

func sessionScopeKey(sessionID, tool string) string { return sessionID + "\x00" + tool }

func allowToolForSession(st *session.Store, sessionID, tool string) {
	if st == nil || sessionID == "" || tool == "" {
		return
	}
	sessionApprovalScopes.mu.Lock()
	defer sessionApprovalScopes.mu.Unlock()
	if sessionApprovalScopes.allowed[st] == nil {
		sessionApprovalScopes.allowed[st] = map[string]bool{}
	}
	sessionApprovalScopes.allowed[st][sessionScopeKey(sessionID, tool)] = true
}

func toolAllowedForSession(st *session.Store, sessionID, tool string) bool {
	if st == nil || sessionID == "" || tool == "" {
		return false
	}
	sessionApprovalScopes.mu.Lock()
	defer sessionApprovalScopes.mu.Unlock()
	return sessionApprovalScopes.allowed[st][sessionScopeKey(sessionID, tool)]
}
