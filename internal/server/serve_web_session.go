package server

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	webSessionIdle     = 12 * time.Hour
	webSessionAbsolute = 7 * 24 * time.Hour
	webSessionMax      = 64

	// Cookie names differ so the Secure __Host- prefix is used on TLS while
	// plain loopback listeners still work.
	webSessionCookiePlain  = "createcode_session"
	webSessionCookieSecure = "__Host-createcode_session"
)

// webSession is one browser login. The store keys sessions by sha256(id) so the
// raw identifier exists only in the cookie.
type webSession struct {
	info         authInfo
	csrf         string
	via          string
	tailnetLogin string
	listener     listenerKind
	created      time.Time
	lastSeen     time.Time
}

// webSessionView is a copy of a stored session returned by Lookup.
type webSessionView struct {
	info         authInfo
	csrf         string
	via          string
	tailnetLogin string
	listener     listenerKind
	created      time.Time
	lastSeen     time.Time
}

// webSessionStore keeps browser sessions in memory. now is injectable so tests
// can advance the clock.
type webSessionStore struct {
	mu       sync.Mutex
	now      func() time.Time
	sessions map[string]*webSession
}

func newWebSessionStore() *webSessionStore {
	return &webSessionStore{now: time.Now, sessions: map[string]*webSession{}}
}

func (s *webSessionStore) currentTime() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func randomSecret() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func sessionKey(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}

// Mint creates a session and returns its identifier and CSRF token. A fresh ID
// is used for every login.
func (s *webSessionStore) Mint(info authInfo, via string, kind listenerKind, tailnetLogin string) (string, string, error) {
	id, err := randomSecret()
	if err != nil {
		return "", "", err
	}
	csrf, err := randomSecret()
	if err != nil {
		return "", "", err
	}
	now := s.currentTime()
	session := &webSession{
		info:         info,
		csrf:         csrf,
		via:          via,
		tailnetLogin: tailnetLogin,
		listener:     kind,
		created:      now,
		lastSeen:     now,
	}
	s.mu.Lock()
	if len(s.sessions) >= webSessionMax {
		s.evictOldestLocked()
	}
	s.sessions[sessionKey(id)] = session
	s.mu.Unlock()
	return id, csrf, nil
}

// Lookup resolves a session for the current listener and tailnet login. Expired
// sessions are removed. A session minted on one listener is rejected on another
// listener, and a tailnet session is rejected when the current login differs.
func (s *webSessionStore) Lookup(id string, kind listenerKind, tailnetLogin string) (webSessionView, bool) {
	if id == "" {
		return webSessionView{}, false
	}
	key := sessionKey(id)
	now := s.currentTime()
	s.mu.Lock()
	defer s.mu.Unlock()
	session := s.sessions[key]
	if session == nil {
		return webSessionView{}, false
	}
	if now.Sub(session.created) >= webSessionAbsolute || now.Sub(session.lastSeen) >= webSessionIdle {
		delete(s.sessions, key)
		return webSessionView{}, false
	}
	if session.listener != kind {
		return webSessionView{}, false
	}
	// Tailnet sessions are always bound to the WhoIs login that minted them.
	if (kind == listenerTailnet && session.tailnetLogin == "") || session.tailnetLogin != tailnetLogin {
		return webSessionView{}, false
	}
	session.lastSeen = now
	return webSessionView{
		info:         session.info,
		csrf:         session.csrf,
		via:          session.via,
		tailnetLogin: session.tailnetLogin,
		listener:     session.listener,
		created:      session.created,
		lastSeen:     session.lastSeen,
	}, true
}

// Delete removes a session. It is used by logout.
func (s *webSessionStore) Delete(id string) {
	if id == "" {
		return
	}
	s.mu.Lock()
	delete(s.sessions, sessionKey(id))
	s.mu.Unlock()
}

// Len reports the number of live sessions. Expired entries are not swept here;
// tests use it to observe the eviction bound.
func (s *webSessionStore) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.sessions)
}

func (s *webSessionStore) evictOldestLocked() {
	oldestKey := ""
	var oldest time.Time
	for key, session := range s.sessions {
		if oldestKey == "" || session.lastSeen.Before(oldest) {
			oldestKey = key
			oldest = session.lastSeen
		}
	}
	if oldestKey != "" {
		delete(s.sessions, oldestKey)
	}
}

func operatorAuthInfo() authInfo {
	return authInfo{subject: "admin", scopes: scopeSet("read write approve admin"), operator: true}
}

func sessionCookieName(r *http.Request) string {
	if r.TLS != nil {
		return webSessionCookieSecure
	}
	return webSessionCookiePlain
}

func sessionCookieValue(r *http.Request) string {
	// Accept only the cookie name that matches the current transport. The
	// __Host- prefix on TLS stops a plain-HTTP or sibling-origin cookie from
	// shadowing the session.
	name := webSessionCookiePlain
	if r.TLS != nil {
		name = webSessionCookieSecure
	}
	cookie, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(cookie.Value)
}

func (s *server) setSessionCookie(w http.ResponseWriter, r *http.Request, id string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName(r),
		Value:    id,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   r.TLS != nil,
	})
}

func (s *server) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName(r),
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   r.TLS != nil,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
	})
}
