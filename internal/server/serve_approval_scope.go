package server

import (
	"sync"

	"github.com/nemuio-o/createcode/internal/session"
)

// approvalSessionScopes remembers "allow for the rest of this session"
// decisions. It lives in memory only and is scoped to one session store, so a
// server restart (a new store) asks again. The zero value is not used; see
// approvalSessionAllow.
type approvalSessionScopes struct {
	mu      sync.Mutex
	allowed map[*session.Store]map[string]bool
}

var sessionApprovalScopes = &approvalSessionScopes{allowed: map[*session.Store]map[string]bool{}}

func sessionScopeKey(sessionID, tool string) string { return sessionID + "\x00" + tool }

// allowToolForSession remembers that the same tool in the same session is
// auto-approved for the rest of this server process.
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

// toolAllowedForSession reports whether the session already allowed this tool.
func toolAllowedForSession(st *session.Store, sessionID, tool string) bool {
	if st == nil || sessionID == "" || tool == "" {
		return false
	}
	sessionApprovalScopes.mu.Lock()
	defer sessionApprovalScopes.mu.Unlock()
	return sessionApprovalScopes.allowed[st][sessionScopeKey(sessionID, tool)]
}
