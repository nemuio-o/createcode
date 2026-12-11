package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeServer struct {
	conn             net.Conn
	uri              string
	silentDefinition bool
	failDefinition   bool
	emptyDiagnostics bool
	mu               sync.Mutex
	requests         []string
	rootURI          string
	openedLanguage   string
	openedText       string
	exited           chan struct{}
	once             sync.Once
}

func newFakeServer(t *testing.T, file string, configure func(*fakeServer)) (*fakeServer, *Client) {
	t.Helper()
	clientConn, serverConn := net.Pipe()
	srv := &fakeServer{conn: serverConn, uri: uriFromPath(file), exited: make(chan struct{})}
	if configure != nil {
		configure(srv)
	}
	go srv.serve()
	c, err := New(context.Background(), clientConn, Options{Root: filepath.Dir(file), Timeout: 3 * time.Second})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return srv, c
}

func (s *fakeServer) serve() {
	defer s.once.Do(func() { close(s.exited) })
	br := bufio.NewReader(s.conn)
	for {
		body, err := readMessage(br)
		if err != nil {
			return
		}
		var m rpcMessage
		if err := json.Unmarshal(body, &m); err != nil {
			return
		}
		if m.Method == "" {
			continue
		}
		s.mu.Lock()
		s.requests = append(s.requests, m.Method)
		s.mu.Unlock()
		switch m.Method {
		case "initialize":
			var init struct {
				RootURI string `json:"rootUri"`
			}
			_ = json.Unmarshal(m.Params, &init)
			s.mu.Lock()
			s.rootURI = init.RootURI
			s.mu.Unlock()
			s.reply(m.ID, map[string]any{"capabilities": map[string]any{}})
		case "shutdown":
			s.reply(m.ID, nil)
		case "exit":
			_ = s.conn.Close()
			return
		case "textDocument/definition":
			if s.silentDefinition {
				continue
			}
			if s.failDefinition {
				_ = writeMessage(s.conn, outgoing{JSONRPC: "2.0", ID: m.ID, Error: &rpcError{Code: -32601, Message: "definition unavailable"}})
				continue
			}
			s.reply(m.ID, map[string]any{
				"targetUri":            s.uri,
				"targetRange":          rng{Start: position{Line: 2, Character: 3}, End: position{Line: 2, Character: 9}},
				"targetSelectionRange": rng{Start: position{Line: 2, Character: 3}, End: position{Line: 2, Character: 9}},
			})
		case "textDocument/references":
			s.reply(m.ID, []lspLocation{
				{URI: s.uri, Range: rng{Start: position{Line: 2, Character: 3}}},
				{URI: s.uri, Range: rng{Start: position{Line: 7, Character: 1}}},
			})
		case "textDocument/didOpen":
			var opened struct {
				TextDocument struct {
					LanguageID string `json:"languageId"`
					Text       string `json:"text"`
				} `json:"textDocument"`
			}
			_ = json.Unmarshal(m.Params, &opened)
			s.mu.Lock()
			s.openedLanguage = opened.TextDocument.LanguageID
			s.openedText = opened.TextDocument.Text
			s.mu.Unlock()
			if s.emptyDiagnostics {
				s.publish(nil)
			} else {
				s.publish([]rawDiagnostic{{
					Range:    rng{Start: position{Line: 4, Character: 2}, End: position{Line: 4, Character: 6}},
					Severity: 1,
					Source:   "gopls",
					Message:  "undefined: thing",
				}})
			}
		default:
			if len(m.ID) > 0 {
				s.reply(m.ID, nil)
			}
		}
	}
}

func (s *fakeServer) reply(id json.RawMessage, result any) {
	if result == nil {
		result = json.RawMessage("null")
	}
	_ = writeMessage(s.conn, outgoing{JSONRPC: "2.0", ID: id, Result: result})
}

func (s *fakeServer) publish(diagnostics []rawDiagnostic) {
	params := publishDiagnosticsParams{URI: s.uri, Diagnostics: diagnostics}
	body, _ := json.Marshal(params)
	_ = writeMessage(s.conn, outgoing{JSONRPC: "2.0", Method: "textDocument/publishDiagnostics", Params: json.RawMessage(body)})
}

func (s *fakeServer) saw(method string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, got := range s.requests {
		if got == method {
			return true
		}
	}
	return false
}

func writeGoFile(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, "main.go")
	if err := os.WriteFile(file, []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestDefinitionReferencesAndDiagnostics(t *testing.T) {
	file := writeGoFile(t)
	srv, c := newFakeServer(t, file, nil)
	defer c.Close()
	ctx := context.Background()

	locs, err := c.Definition(ctx, file, 3, 4)
	if err != nil {
		t.Fatalf("Definition: %v", err)
	}
	if len(locs) != 1 || locs[0].Path != file || locs[0].Line != 3 || locs[0].Column != 4 {
		t.Fatalf("definition = %+v", locs)
	}

	refs, err := c.References(ctx, file, 3, 4)
	if err != nil {
		t.Fatalf("References: %v", err)
	}
	if len(refs) != 2 || refs[1].Line != 8 || refs[1].Column != 2 {
		t.Fatalf("references = %+v", refs)
	}

	diags, err := c.Diagnostics(ctx, file)
	if err != nil {
		t.Fatalf("Diagnostics: %v", err)
	}
	if len(diags) != 1 || diags[0].Path != file || diags[0].Line != 5 || diags[0].Column != 3 ||
		diags[0].Severity != "error" || diags[0].Message != "undefined: thing" {
		t.Fatalf("diagnostics = %+v", diags)
	}

	if err := c.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	select {
	case <-srv.exited:
	case <-time.After(3 * time.Second):
		t.Fatal("server did not exit after Close")
	}
	if !srv.saw("shutdown") || !srv.saw("exit") {
		t.Fatalf("requests = %v", srv.requests)
	}
	srv.mu.Lock()
	rootURI, language, text := srv.rootURI, srv.openedLanguage, srv.openedText
	srv.mu.Unlock()
	if !strings.HasPrefix(rootURI, "file:///") {
		t.Fatalf("initialize rootUri = %q", rootURI)
	}
	if language != "go" || !strings.Contains(text, "package main") {
		t.Fatalf("didOpen languageId = %q text = %q", language, text)
	}
}

func TestDiagnosticsReturnsCachedResult(t *testing.T) {
	file := writeGoFile(t)
	_, c := newFakeServer(t, file, nil)
	defer c.Close()
	if _, err := c.Diagnostics(context.Background(), file); err != nil {
		t.Fatalf("first Diagnostics: %v", err)
	}
	start := time.Now()
	diags, err := c.Diagnostics(context.Background(), file)
	if err != nil || len(diags) != 1 {
		t.Fatalf("second Diagnostics = %+v, err = %v", diags, err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("second Diagnostics waited %s; want the cached result", elapsed)
	}
}

func TestParseLocationShapes(t *testing.T) {
	plain := json.RawMessage(`{"uri":"file:///tmp/a.go","range":{"start":{"line":1,"character":2},"end":{"line":1,"character":3}}}`)
	locs, err := parseLocations(plain)
	if err != nil || len(locs) != 1 || locs[0].Line != 2 || locs[0].Column != 3 {
		t.Fatalf("plain location = %+v, err = %v", locs, err)
	}
	link := json.RawMessage(`[{"targetUri":"file:///tmp/a.go","targetRange":{"start":{"line":4,"character":0}},"targetSelectionRange":{"start":{"line":4,"character":5}}}]`)
	locs, err = parseLocations(link)
	if err != nil || len(locs) != 1 || locs[0].Line != 5 || locs[0].Column != 6 {
		t.Fatalf("location link = %+v, err = %v", locs, err)
	}
	if locs, err := parseLocations(json.RawMessage(`null`)); err != nil || locs != nil {
		t.Fatalf("null = %+v, err = %v", locs, err)
	}
}

func TestEmptyDiagnostics(t *testing.T) {
	file := writeGoFile(t)
	_, c := newFakeServer(t, file, func(s *fakeServer) { s.emptyDiagnostics = true })
	defer c.Close()
	diags, err := c.Diagnostics(context.Background(), file)
	if err != nil {
		t.Fatalf("Diagnostics: %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("diagnostics = %+v, want none", diags)
	}
}

func TestDefinitionTimeout(t *testing.T) {
	file := writeGoFile(t)
	clientConn, serverConn := net.Pipe()
	srv := &fakeServer{conn: serverConn, uri: uriFromPath(file), silentDefinition: true, exited: make(chan struct{})}
	go srv.serve()
	c, err := New(context.Background(), clientConn, Options{Root: filepath.Dir(file), Timeout: 150 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Definition(context.Background(), file, 1, 1); err == nil || !strings.Contains(err.Error(), "deadline exceeded") {
		t.Fatalf("err = %v, want a timeout", err)
	}
}

func TestServerErrorIsReturned(t *testing.T) {
	file := writeGoFile(t)
	_, c := newFakeServer(t, file, func(s *fakeServer) { s.failDefinition = true })
	defer c.Close()
	if _, err := c.Definition(context.Background(), file, 1, 1); err == nil || !strings.Contains(err.Error(), "definition unavailable") {
		t.Fatalf("err = %v", err)
	}
}

func TestPositionValidation(t *testing.T) {
	file := writeGoFile(t)
	_, c := newFakeServer(t, file, nil)
	defer c.Close()
	if _, err := c.Definition(context.Background(), file, 0, 1); err == nil {
		t.Fatal("expected an error for a 0-based line")
	}
}

func TestStartUnavailable(t *testing.T) {
	t.Setenv("CREATECODE_LSP_GOPLS", "createcode-definitely-missing-lsp")
	if _, err := Start(context.Background(), Options{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
}

func TestURIFromPathRoundTrip(t *testing.T) {
	file := writeGoFile(t)
	uri := uriFromPath(file)
	if !strings.HasPrefix(uri, "file:///") || strings.Contains(uri, "\\") {
		t.Fatalf("uri = %q", uri)
	}
	if got := pathFromURI(uri); got != file {
		t.Fatalf("pathFromURI = %q, want %q", got, file)
	}
}

func TestURICanonicalizesWindowsDrive(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows drive letters only")
	}
	uri := uriFromPath(strings.ToLower(writeGoFile(t)))
	if !strings.HasPrefix(uri, "file:///") {
		t.Fatalf("uri = %q", uri)
	}
	drive := uri[len("file:///"):]
	if drive[0] < 'A' || drive[0] > 'Z' || drive[1] != ':' {
		t.Fatalf("drive = %q, want an upper-case drive letter", drive[:2])
	}
	if pathKey(`c:\Work\x.go`) != pathKey(`C:\work\X.GO`) {
		t.Fatal("pathKey should fold Windows case")
	}
}
