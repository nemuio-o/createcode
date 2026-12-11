package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/nemuio-o/createcode/internal/mcp"
	"github.com/nemuio-o/createcode/internal/tool"
)

// mcpAuthFlowLimit bounds one browser sign-in; it matches the loopback
// callback wait in internal/mcp.
const mcpAuthFlowLimit = 5 * time.Minute

// mcpSignIn is the in-memory state of one browser sign-in started from the
// desktop. Only the status, the authorization URL and an error message are
// kept; tokens go straight to the token store and are never returned.
type mcpSignIn struct {
	status string // "pending" or "failed"
	url    string
	err    string
	cancel context.CancelFunc
}

var mcpSignIns = struct {
	sync.Mutex
	byName map[string]*mcpSignIn
}{byName: map[string]*mcpSignIn{}}

type mcpAuthState struct {
	Status    string `json:"status"`
	URL       string `json:"url,omitempty"`
	Error     string `json:"error,omitempty"`
	ExpiresAt string `json:"expiresAt,omitempty"`
}

// mcpAuthView summarises the saved credential and any sign-in in progress for
// an HTTP MCP server. It never includes token values.
func mcpAuthView(name string) map[string]any {
	view := map[string]any{"signedIn": false, "expired": false, "scopes": []string{}}
	if tokens, err := mcp.LoadTokens(name); err == nil && tokens != nil && tokens.AccessToken != "" {
		expired := !tokens.ExpiresAt.IsZero() && time.Now().After(tokens.ExpiresAt) && tokens.RefreshToken == ""
		view["signedIn"] = !expired
		view["expired"] = expired
		if !tokens.ExpiresAt.IsZero() {
			view["expiresAt"] = tokens.ExpiresAt.UTC().Format(time.RFC3339)
		}
		if len(tokens.GrantedScopes) > 0 {
			view["scopes"] = tokens.GrantedScopes
		}
	}
	mcpSignIns.Lock()
	if flow := mcpSignIns.byName[name]; flow != nil {
		item := map[string]any{"status": flow.status}
		if flow.status == "pending" {
			item["url"] = flow.url
		}
		if flow.err != "" {
			item["error"] = flow.err
		}
		view["flow"] = item
	}
	mcpSignIns.Unlock()
	return view
}

func mcpSignInStatus(name string) mcpAuthState {
	mcpSignIns.Lock()
	flow := mcpSignIns.byName[name]
	var state mcpAuthState
	if flow != nil {
		state = mcpAuthState{Status: flow.status, URL: flow.url, Error: flow.err}
		if flow.status != "pending" {
			state.URL = ""
		}
	}
	mcpSignIns.Unlock()
	if state.Status != "" {
		return state
	}
	view := mcpAuthView(name)
	state.Status = "signed_out"
	if signedIn, _ := view["signedIn"].(bool); signedIn {
		state.Status = "signed_in"
	}
	if expires, ok := view["expiresAt"].(string); ok {
		state.ExpiresAt = expires
	}
	return state
}

// handleMCPAuth lets the desktop sign in to an HTTP MCP server with OAuth,
// check the result, cancel a pending sign-in, or sign out.
//
// The browser callback listens on this server's loopback interface and the
// token is saved for every session the server runs, so only the server's own
// token (the operator) may use it; API tokens are refused even with the admin
// scope.
func (s *server) handleMCPAuth(w http.ResponseWriter, r *http.Request) {
	if info, ok := authFrom(r.Context()); ok && !info.operator {
		writeProblemCode(w, http.StatusForbidden, "operator_only", "only the server token can sign in to MCP servers")
		return
	}
	switch r.Method {
	case http.MethodGet:
		name := strings.TrimSpace(r.URL.Query().Get("name"))
		if _, ok := s.mcpHTTPServer(w, r, name); !ok {
			return
		}
		writeJSON(w, http.StatusOK, mcpSignInStatus(name))
	case http.MethodPost:
		var input struct {
			Name   string `json:"name"`
			Action string `json:"action"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid body", `send {"name": "...", "action": "start" | "cancel" | "signout"}`)
			return
		}
		name := strings.TrimSpace(input.Name)
		entry, ok := s.mcpHTTPServer(w, r, name)
		if !ok {
			return
		}
		switch input.Action {
		case "start":
			s.startMCPSignIn(w, name, strings.TrimSpace(entry.Config.URL))
		case "cancel":
			stopMCPSignIn(name)
			writeJSON(w, http.StatusOK, mcpSignInStatus(name))
		case "signout":
			stopMCPSignIn(name)
			if err := mcp.DeleteTokens(name); err != nil {
				writeProblem(w, http.StatusInternalServerError, "sign-out failed", err.Error())
				return
			}
			tool.RefreshMCPTools()
			writeJSON(w, http.StatusOK, mcpSignInStatus(name))
		default:
			writeProblem(w, http.StatusBadRequest, "invalid action", `action must be "start", "cancel" or "signout"`)
		}
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or POST")
	}
}

// mcpHTTPServer resolves name to a configured MCP server with a URL, writing
// the problem response when it is missing or is not an HTTP server.
func (s *server) mcpHTTPServer(w http.ResponseWriter, r *http.Request, name string) (mcp.Entry, bool) {
	if name == "" {
		writeProblem(w, http.StatusBadRequest, "missing name", "name the MCP server")
		return mcp.Entry{}, false
	}
	entry, ok := mcp.Resolve(workspaceRoot(r)).Config.Lookup(name)
	if !ok {
		writeProblem(w, http.StatusNotFound, "not found", "no MCP server "+name)
		return mcp.Entry{}, false
	}
	if strings.TrimSpace(entry.Config.URL) == "" {
		writeProblem(w, http.StatusBadRequest, "not an HTTP server", "sign-in is only available for MCP servers with a URL")
		return mcp.Entry{}, false
	}
	return entry, true
}

func (s *server) startMCPSignIn(w http.ResponseWriter, name, resource string) {
	mcpSignIns.Lock()
	if flow := mcpSignIns.byName[name]; flow != nil && flow.status == "pending" {
		state := mcpAuthState{Status: "pending", URL: flow.url}
		mcpSignIns.Unlock()
		writeJSON(w, http.StatusOK, state)
		return
	}
	delete(mcpSignIns.byName, name)
	mcpSignIns.Unlock()

	cfg := mcp.OAuthConfig{ServerName: name, Resource: resource}
	if saved, err := mcp.LoadTokens(name); err == nil && saved != nil {
		cfg.ClientID = saved.ClientID
		cfg.Scopes = append([]string(nil), saved.GrantedScopes...)
	}
	ctx, cancel := context.WithTimeout(context.Background(), mcpAuthFlowLimit)
	flow, err := mcp.StartAuth(ctx, cfg)
	if err != nil {
		cancel()
		if errors.Is(err, mcp.ErrAuthInProgress) {
			writeProblemCode(w, http.StatusConflict, "auth_in_progress", "a sign-in for "+name+" is already running (for example from the CLI); finish or cancel it first")
			return
		}
		writeProblem(w, http.StatusBadGateway, "sign-in could not start", err.Error())
		return
	}
	entry := &mcpSignIn{status: "pending", url: flow.URL(), cancel: cancel}
	mcpSignIns.Lock()
	mcpSignIns.byName[name] = entry
	mcpSignIns.Unlock()

	go func() {
		defer cancel()
		defer flow.Close()
		code, scope, waitErr := flow.Wait(ctx)
		var tokens *mcp.OAuthTokens
		if waitErr == nil {
			tokens, waitErr = flow.Complete(ctx, code, scope)
		}
		if waitErr == nil {
			waitErr = mcp.SaveTokens(name, tokens)
		}
		mcpSignIns.Lock()
		defer mcpSignIns.Unlock()
		if mcpSignIns.byName[name] != entry {
			return // cancelled or replaced
		}
		if waitErr != nil {
			if errors.Is(waitErr, context.Canceled) {
				delete(mcpSignIns.byName, name)
				return
			}
			entry.status, entry.err, entry.url = "failed", waitErr.Error(), ""
			return
		}
		delete(mcpSignIns.byName, name)
		tool.RefreshMCPTools()
	}()
	writeJSON(w, http.StatusOK, mcpAuthState{Status: "pending", URL: entry.url})
}

// stopMCPSignIn cancels a pending sign-in for name and forgets any failure.
func stopMCPSignIn(name string) {
	mcpSignIns.Lock()
	flow := mcpSignIns.byName[name]
	delete(mcpSignIns.byName, name)
	mcpSignIns.Unlock()
	if flow != nil && flow.cancel != nil {
		flow.cancel()
	}
}
