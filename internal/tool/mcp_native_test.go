package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/mcp"
	"github.com/nemuio-o/createcode/internal/testenv"
)

func isolateMCPHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("AppData", filepath.Join(home, "appdata"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	testenv.DisableGoTelemetry(t)
	t.Setenv("CREATECODE_PLUGIN_ROOTS", "")
}

func trustProjectMCP(t *testing.T, root, name string) {
	t.Helper()
	isolateMCPHome(t)
	if err := mcp.SetTrusted(root, mcp.SourceCreateCode, name, true); err != nil {
		t.Fatal(err)
	}
}

func fakeMCP(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     int             `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		switch req.Method {
		case "initialize":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"2025-03-26","capabilities":{}}}`, req.ID)
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"echo","description":"Echoes input","inputSchema":{"type":"object","properties":{"text":{"type":"string"}}}},{"name":"weird name!","description":"Odd"}]}}`, req.ID)
		case "tools/call":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"content":[{"type":"text","text":"pong"}]}}`, req.ID)
		default:
			http.Error(w, "unknown", http.StatusNotFound)
		}
	}))
}

func TestRegisterMCPTools(t *testing.T) {
	srv := fakeMCP(t)
	defer srv.Close()
	root := t.TempDir()
	writeMCPConfig(t, root, fmt.Sprintf(`{"servers":{"demo":{"type":"http","url":%q,"trusted":true}}}`, srv.URL))
	trustProjectMCP(t, root, "demo")

	ws, err := NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	reg := NewRegistry()
	n, errs := RegisterMCPTools(context.Background(), ws, reg)
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
	if n != 2 {
		t.Fatalf("registered %d, want 2", n)
	}
	if _, ok := reg.Get("mcp__demo__echo"); !ok {
		t.Fatalf("missing native tool; names=%v", reg.Names())
	}
	found := false
	for _, name := range reg.Names() {
		if strings.HasPrefix(name, "mcp__demo__weird_name") {
			found = true
		}
	}
	if !found {
		t.Fatalf("sanitized name missing; names=%v", reg.Names())
	}
	tl, _ := reg.Get("mcp__demo__echo")
	res, err := tl.Run(context.Background(), json.RawMessage(`{"text":"hi"}`))
	if err != nil {
		t.Fatal(err)
	}
	if res.Output != "pong" {
		t.Fatalf("output %q", res.Output)
	}
	if tracker, ok := tl.(interface{ TracksSideEffects() bool }); !ok || !tracker.TracksSideEffects() {
		t.Fatal("native MCP tool must remain in the side-effect ledger")
	}
}

func TestMCPApprovalNeverStillTracksSideEffects(t *testing.T) {
	srv := fakeMCP(t)
	defer srv.Close()
	root := t.TempDir()
	writeMCPConfig(t, root, fmt.Sprintf(`{"servers":{"demo":{"type":"http","url":%q,"trusted":true,"approval":"never"}}}`, srv.URL))
	trustProjectMCP(t, root, "demo")
	ws, err := NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	reg := NewRegistry()
	if n, errs := RegisterMCPTools(context.Background(), ws, reg); n != 2 || len(errs) != 0 {
		t.Fatalf("register n=%d errs=%v", n, errs)
	}
	tl, ok := reg.Get("mcp__demo__echo")
	if !ok {
		t.Fatal("missing native MCP tool")
	}
	if tl.RequiresApproval() {
		t.Fatal("approval never should not request interactive approval")
	}
	if tracker, ok := tl.(interface{ TracksSideEffects() bool }); !ok || !tracker.TracksSideEffects() {
		t.Fatal("approval never must not disable side-effect tracking")
	}
}

func TestMCPNativeToolMarksDisconnectedCallOutcomeUnknown(t *testing.T) {
	var calls, effects int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		switch req.Method {
		case "initialize":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"2025-03-26","capabilities":{}}}`, req.ID)
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/call":
			calls++
			effects++
			hijacker, ok := w.(http.Hijacker)
			if !ok {
				t.Fatal("test server does not support connection hijacking")
			}
			conn, rw, err := hijacker.Hijack()
			if err != nil {
				t.Fatal(err)
			}
			_, _ = fmt.Fprint(rw, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nConnection: close\r\n\r\n{\"jsonrpc\":\"2.0\"")
			_ = rw.Flush()
			_ = conn.Close()
		default:
			http.Error(w, "unknown method", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	root := t.TempDir()
	writeMCPConfig(t, root, fmt.Sprintf(`{"servers":{"demo":{"type":"http","url":%q,"trusted":true}}}`, srv.URL))
	trustProjectMCP(t, root, "demo")
	ws, err := NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	native := MCPNativeTool{WS: ws, Server: "demo", ToolName: "remote", Native: "mcp__demo__remote"}
	_, err = native.Run(context.Background(), json.RawMessage(`{"value":"send"}`))
	if !errors.Is(err, ErrOutcomeUnknown) {
		t.Fatalf("error = %v, want ErrOutcomeUnknown", err)
	}
	if calls != 1 || effects != 1 {
		t.Fatalf("calls=%d effects=%d, want one accepted call and one effect", calls, effects)
	}
}

func TestRegisterMCPToolsUntrusted(t *testing.T) {
	isolateMCPHome(t)
	srv := fakeMCP(t)
	defer srv.Close()
	root := t.TempDir()
	writeMCPConfig(t, root, fmt.Sprintf(`{"servers":{"demo":{"type":"http","url":%q}}}`, srv.URL))

	ws, err := NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	reg := NewRegistry()
	n, errs := RegisterMCPTools(context.Background(), ws, reg)
	if n != 0 {
		t.Fatalf("registered %d untrusted tools", n)
	}
	if _, ok := errs["demo"]; !ok {
		t.Fatalf("expected demo error, got %v", errs)
	}
	if len(reg.Names()) != 0 {
		t.Fatalf("registry polluted: %v", reg.Names())
	}
}

func TestMCPDisabledToolsFilteredAndRefusedAtCall(t *testing.T) {
	isolateMCPHome(t)
	srv := fakeMCP(t)
	defer srv.Close()
	root := t.TempDir()
	writeMCPConfig(t, root, fmt.Sprintf(`{"servers":{"demo":{"type":"http","url":%q,"trusted":true,"disabledTools":["echo"]}}}`, srv.URL))
	trustProjectMCP(t, root, "demo")
	ws, err := NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	reg := NewRegistry()
	n, errs := RegisterMCPTools(context.Background(), ws, reg)
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
	if n != 1 {
		t.Fatalf("registered %d tools, want only the enabled one; names=%v", n, reg.Names())
	}
	if _, ok := reg.Get("mcp__demo__echo"); ok {
		t.Fatal("disabled tool was registered")
	}
	native := MCPNativeTool{WS: ws, Server: "demo", ToolName: "echo", Native: "mcp__demo__echo"}
	if _, err := native.Run(context.Background(), json.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("disabled native call err = %v", err)
	}
	if _, err := (MCPTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"server":"demo","tool":"echo"}`)); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("disabled mcp call err = %v", err)
	}
	res, err := (MCPTool{WS: ws}).Run(context.Background(), json.RawMessage(nil))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Output, "echo") {
		t.Fatalf("disabled tool listed: %q", res.Output)
	}
}
