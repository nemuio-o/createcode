package provider

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// CommandCodeSessionHeader names the conversation id that Command Code's
// Provider API requires on chat requests from 2026-12-23 00:00 UTC. Requests
// without it fail with 400 session_id_required.
const CommandCodeSessionHeader = "CommandCode-Session-Id"

const maxSessionIDLength = 256

type sessionIDKey struct{}

// WithSessionID ties provider requests made with ctx to one conversation, so
// every turn of that conversation sends the same session id. An empty id
// clears an inherited conversation; the client then uses its own id.
func WithSessionID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, sessionIDKey{}, strings.TrimSpace(id))
}

func sessionIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(sessionIDKey{}).(string)
	if !validSessionID(id) {
		return ""
	}
	return id
}

// validSessionID accepts what Command Code accepts: printable ASCII, at most
// 256 characters.
func validSessionID(id string) bool {
	if id == "" || len(id) > maxSessionIDLength {
		return false
	}
	for i := 0; i < len(id); i++ {
		if id[i] < 0x20 || id[i] > 0x7e {
			return false
		}
	}
	return true
}

func newClientSessionID() string {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err == nil {
		return hex.EncodeToString(buf[:])
	}
	return fmt.Sprintf("%x", time.Now().UnixNano())
}

func isCommandCodeHost(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "commandcode.ai" || strings.HasSuffix(host, ".commandcode.ai")
}

func commandCodeSessionFor(baseURL string) string {
	if !isCommandCodeHost(baseURL) {
		return ""
	}
	return newClientSessionID()
}

// setCommandCodeSession sends the conversation id from the request context,
// or the client's own id when the caller gave none.
func setCommandCodeSession(req *http.Request, fallback string) {
	if fallback == "" {
		return
	}
	id := sessionIDFromContext(req.Context())
	if id == "" {
		id = fallback
	}
	req.Header.Set(CommandCodeSessionHeader, id)
}
