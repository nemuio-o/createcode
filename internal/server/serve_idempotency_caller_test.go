package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// idempotencyCallerHarness returns a server and a handler that runs the real
// authorize -> idempotency chain in front of a counter handler. Each execution
// writes a distinct body so a test can tell a replay from a fresh run.
func idempotencyCallerHarness(t *testing.T) (*server, http.Handler, *int32) {
	t.Helper()
	s := newTestServer(t, 2, time.Second)
	s.token = "caller-operator-token"
	var calls int32
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"call":` + itoa(int(n)) + `}`))
	})
	return s, s.authorize(s.idempotency(next)), &calls
}

// itoa avoids importing strconv only for a one-line body; the value is a small
// positive counter.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func idempotencyBrowserRequest(t *testing.T, path, sessionID, csrf, body, key string) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Host = "127.0.0.1:8090"
	req.Header.Set("Origin", "http://127.0.0.1:8090")
	req.Header.Set("X-CreateCode-CSRF", csrf)
	req.Header.Set("Idempotency-Key", key)
	req.AddCookie(&http.Cookie{Name: webSessionCookiePlain, Value: sessionID})
	return req
}

func idempotencyBearerRequest(path, token, body, key string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Idempotency-Key", key)
	return req
}

func serveIdempotencyRequest(t *testing.T, h http.Handler, req *http.Request) (int, string, bool) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String(), rec.Header().Get("Idempotent-Replay") == "true"
}

// A repeated Idempotency-Key from the same caller still replays the stored
// response exactly as before caller scoping was added.
func TestIdempotencyCallerSameCallerReplays(t *testing.T) {
	s, h, calls := idempotencyCallerHarness(t)
	const path = "/api/v1/idempotency-caller-same"
	const body = `{"prompt":"same"}`

	firstCode, firstBody, firstReplay := serveIdempotencyRequest(t, h, idempotencyBearerRequest(path, s.token, body, "same-key"))
	secondCode, secondBody, secondReplay := serveIdempotencyRequest(t, h, idempotencyBearerRequest(path, s.token, body, "same-key"))

	if firstCode != http.StatusOK || secondCode != http.StatusOK {
		t.Fatalf("statuses = %d,%d; want 200,200", firstCode, secondCode)
	}
	if firstReplay || !secondReplay {
		t.Fatalf("replay flags = %v,%v; want false,true", firstReplay, secondReplay)
	}
	if firstBody != secondBody {
		t.Fatalf("replay body = %q, want %q", secondBody, firstBody)
	}
	if got := atomic.LoadInt32(calls); got != 1 {
		t.Fatalf("handler calls = %d, want 1", got)
	}
}

// Two browser sessions sharing an Idempotency-Key on the same path must each
// execute and must not receive the other session's stored body.
func TestIdempotencyCallerDistinctBrowserSessions(t *testing.T) {
	s, h, calls := idempotencyCallerHarness(t)
	const path = "/api/v1/idempotency-caller-browser"
	const body = `{"prompt":"browser"}`

	firstID, firstCSRF, err := s.sessions.Mint(operatorAuthInfo(), "token", listenerLoopback, "")
	if err != nil {
		t.Fatal(err)
	}
	secondID, secondCSRF, err := s.sessions.Mint(operatorAuthInfo(), "token", listenerLoopback, "")
	if err != nil {
		t.Fatal(err)
	}

	firstCode, firstBody, firstReplay := serveIdempotencyRequest(t, h, idempotencyBrowserRequest(t, path, firstID, firstCSRF, body, "shared-browser-key"))
	secondCode, secondBody, secondReplay := serveIdempotencyRequest(t, h, idempotencyBrowserRequest(t, path, secondID, secondCSRF, body, "shared-browser-key"))

	if firstCode != http.StatusOK || secondCode != http.StatusOK {
		t.Fatalf("statuses = %d,%d; want 200,200", firstCode, secondCode)
	}
	if firstReplay || secondReplay {
		t.Fatalf("replay flags = %v,%v; want false,false", firstReplay, secondReplay)
	}
	if firstBody == secondBody {
		t.Fatalf("second session received the first session's body %q", secondBody)
	}
	if got := atomic.LoadInt32(calls); got != 2 {
		t.Fatalf("handler calls = %d, want 2", got)
	}
}

// The operator bearer token and a cookie session are different callers even
// when they use the same key and body on the same path.
func TestIdempotencyCallerOperatorAndBrowserIndependent(t *testing.T) {
	s, h, calls := idempotencyCallerHarness(t)
	const path = "/api/v1/idempotency-caller-operator"
	const body = `{"prompt":"mixed"}`

	sessionID, csrf, err := s.sessions.Mint(operatorAuthInfo(), "token", listenerLoopback, "")
	if err != nil {
		t.Fatal(err)
	}

	operatorCode, operatorBody, operatorReplay := serveIdempotencyRequest(t, h, idempotencyBearerRequest(path, s.token, body, "shared-mixed-key"))
	browserCode, browserBody, browserReplay := serveIdempotencyRequest(t, h, idempotencyBrowserRequest(t, path, sessionID, csrf, body, "shared-mixed-key"))

	if operatorCode != http.StatusOK || browserCode != http.StatusOK {
		t.Fatalf("statuses = %d,%d; want 200,200", operatorCode, browserCode)
	}
	if operatorReplay || browserReplay {
		t.Fatalf("replay flags = %v,%v; want false,false", operatorReplay, browserReplay)
	}
	if operatorBody == browserBody {
		t.Fatalf("browser received the operator's body %q", browserBody)
	}
	if got := atomic.LoadInt32(calls); got != 2 {
		t.Fatalf("handler calls = %d, want 2", got)
	}
}

// A pending record blocks only the caller that claimed it; a different caller
// reusing the key runs independently instead of receiving a 409.
func TestIdempotencyCallerPendingIsPerCaller(t *testing.T) {
	s, h, calls := idempotencyCallerHarness(t)
	const path = "/api/v1/idempotency-caller-pending"
	const key = "pending-shared-key"
	const body = `{"prompt":"pending"}`

	operatorProbe := idempotencyBearerRequest(path, s.token, body, key)
	operatorProbe = operatorProbe.WithContext(context.WithValue(operatorProbe.Context(), authCtxKey{}, operatorAuthInfo()))
	operatorScope := "POST " + path + "|" + hashToken(s.token) + "|" + idempotencyCaller(operatorProbe)

	if claimed, err := s.ledger.IdemClaim(context.Background(), operatorScope, key, "request-hash", time.Now().UnixMilli()); err != nil || !claimed {
		t.Fatalf("pre-claim = %v, %v", claimed, err)
	}

	sessionID, csrf, err := s.sessions.Mint(operatorAuthInfo(), "token", listenerLoopback, "")
	if err != nil {
		t.Fatal(err)
	}

	operatorCode, _, operatorReplay := serveIdempotencyRequest(t, h, idempotencyBearerRequest(path, s.token, body, key))
	if operatorCode != http.StatusConflict || operatorReplay {
		t.Fatalf("operator pending = %d replay=%v; want 409,false", operatorCode, operatorReplay)
	}
	if got := atomic.LoadInt32(calls); got != 0 {
		t.Fatalf("handler ran for the pending caller: %d", got)
	}

	browserCode, browserBody, browserReplay := serveIdempotencyRequest(t, h, idempotencyBrowserRequest(t, path, sessionID, csrf, body, key))
	if browserCode != http.StatusOK || browserReplay {
		t.Fatalf("browser with same key = %d replay=%v; want 200,false", browserCode, browserReplay)
	}
	if !strings.Contains(browserBody, `"call":1`) {
		t.Fatalf("browser body = %q, want its own execution", browserBody)
	}
	if got := atomic.LoadInt32(calls); got != 1 {
		t.Fatalf("handler calls = %d, want 1", got)
	}
}

// Browser sessions reach the API through /desktop-api/request, which drops the
// cookie and authenticates every session as the operator. The handler records
// the browser session in the context, and that must still separate callers.
func TestIdempotencyCallerSeparatesDesktopDispatchedSessions(t *testing.T) {
	ctx := withInternalAuth(context.Background(), operatorAuthInfo())
	newReq := func(c context.Context) *http.Request {
		return httptest.NewRequest(http.MethodPost, "/api/v1/approvals/ap1/allow", nil).WithContext(c)
	}
	operator := idempotencyCaller(newReq(ctx))
	first := idempotencyCaller(newReq(withIdempotencyCaller(ctx, "session:"+sessionKey("cookie-a"))))
	again := idempotencyCaller(newReq(withIdempotencyCaller(ctx, "session:"+sessionKey("cookie-a"))))
	second := idempotencyCaller(newReq(withIdempotencyCaller(ctx, "session:"+sessionKey("cookie-b"))))
	if first != again {
		t.Fatal("the same browser session must map to one caller")
	}
	if first == second || first == operator || second == operator {
		t.Fatalf("browser sessions and the operator must not share a caller: %s %s %s", first, second, operator)
	}
	for _, id := range []string{first, second} {
		if strings.Contains(id, "cookie-") || strings.Contains(id, "session:") {
			t.Fatalf("caller id is not hashed: %q", id)
		}
	}
}
