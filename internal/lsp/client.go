// Package lsp implements the small slice of the Language Server Protocol the
// agent needs: definition, references and push diagnostics over stdio JSON-RPC.
package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrUnavailable reports that the language server binary is not installed.
var ErrUnavailable = errors.New("language server unavailable")

const (
	defaultTimeout   = 30 * time.Second
	shutdownTimeout  = 3 * time.Second
	maxMessageLength = 64 << 20
)

// Options configures a Client.
type Options struct {
	// Command is the language server binary. Empty means CREATECODE_LSP_GOPLS
	// or gopls.
	Command string
	// Args are passed to the language server.
	Args []string
	// Root is the workspace root sent as rootUri during initialize.
	Root string
	// Timeout bounds every request and the diagnostics wait; zero means 30s.
	Timeout time.Duration
}

func (o Options) timeout() time.Duration {
	if o.Timeout > 0 {
		return o.Timeout
	}
	return defaultTimeout
}

// Command returns the configured language server command.
func Command() string {
	if v := strings.TrimSpace(os.Getenv("CREATECODE_LSP_GOPLS")); v != "" {
		return v
	}
	return "gopls"
}

// Client is a minimal JSON-RPC language server client. Its methods are safe for
// concurrent use.
type Client struct {
	conn    io.ReadWriteCloser
	br      *bufio.Reader
	timeout time.Duration
	cmd     *exec.Cmd

	wmu sync.Mutex
	mu  sync.Mutex

	nextID  int
	pending map[string]chan rpcMessage
	diags   map[string]diagEntry
	waiters map[string][]chan struct{}
	opened  map[string]bool
	err     error

	done       chan struct{}
	readerDone chan struct{}
	doneOnce   sync.Once
	failOnce   sync.Once
	closeOnce  sync.Once
}

type diagEntry struct {
	items []Diagnostic
}

// Start launches the language server and performs the initialize handshake.
// The caller owns the returned Client and must Close it. A missing binary is
// reported as ErrUnavailable.
func Start(ctx context.Context, opts Options) (*Client, error) {
	bin := strings.TrimSpace(opts.Command)
	if bin == "" {
		bin = Command()
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		return nil, fmt.Errorf("%w: %s not found in PATH", ErrUnavailable, bin)
	}
	cmd := exec.Command(path, opts.Args...)
	if root := strings.TrimSpace(opts.Root); root != "" {
		cmd.Dir = root
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c, err := New(ctx, streamConn{r: stdout, w: stdin}, opts)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, err
	}
	c.cmd = cmd
	return c, nil
}

// New performs the initialize handshake over an existing connection. Tests use
// it to run a language server in-process.
func New(ctx context.Context, conn io.ReadWriteCloser, opts Options) (*Client, error) {
	c := &Client{
		conn:    conn,
		br:      bufio.NewReader(conn),
		timeout: opts.timeout(),
		pending: map[string]chan rpcMessage{},
		diags:   map[string]diagEntry{},
		waiters: map[string][]chan struct{}{},
		opened:  map[string]bool{},
		done:    make(chan struct{}),

		readerDone: make(chan struct{}),
	}
	go c.readLoop()

	params := map[string]any{
		"processId": nil,
		"capabilities": map[string]any{
			"textDocument": map[string]any{
				"definition":         map[string]any{"linkSupport": true},
				"references":         map[string]any{},
				"publishDiagnostics": map[string]any{"relatedInformation": false},
				"hover":              map[string]any{"contentFormat": []string{"plaintext"}},
			},
			"workspace": map[string]any{"workspaceFolders": true},
		},
	}
	if root := strings.TrimSpace(opts.Root); root != "" {
		abs, err := filepath.Abs(root)
		if err != nil {
			abs = root
		}
		params["rootUri"] = uriFromPath(abs)
		params["rootPath"] = abs
		params["workspaceFolders"] = []map[string]string{{"uri": uriFromPath(abs), "name": filepath.Base(abs)}}
	}
	if err := c.call(ctx, "initialize", params, nil); err != nil {
		c.fail(err)
		_ = conn.Close()
		return nil, err
	}
	if err := c.notify(ctx, "initialized", map[string]any{}); err != nil {
		c.fail(err)
		_ = conn.Close()
		return nil, err
	}
	return c, nil
}

// Close asks the server to shut down and releases the connection. It is safe to
// call more than once.
func (c *Client) Close() error {
	c.closeOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		_ = c.call(ctx, "shutdown", nil, nil)
		_ = c.notify(ctx, "exit", nil)
		cancel()
		if c.cmd != nil {
			select {
			case <-c.readerDone:
			case <-time.After(shutdownTimeout):
				_ = c.conn.Close()
				_ = c.cmd.Process.Kill()
			}
			waited := make(chan struct{})
			go func() {
				_ = c.cmd.Wait()
				close(waited)
			}()
			select {
			case <-waited:
			case <-time.After(shutdownTimeout):
				_ = c.cmd.Process.Kill()
				<-waited
			}
		}
		_ = c.conn.Close()
		select {
		case <-c.readerDone:
		case <-time.After(time.Second):
		}
	})
	return nil
}

// Definition resolves the declaration at a 1-based line and column.
func (c *Client) Definition(ctx context.Context, file string, line, column int) ([]Location, error) {
	var result json.RawMessage
	if err := c.positionRequest(ctx, "textDocument/definition", file, line, column, nil, &result); err != nil {
		return nil, err
	}
	return parseLocations(result)
}

// References lists every reference at a 1-based line and column, including the
// declaration itself.
func (c *Client) References(ctx context.Context, file string, line, column int) ([]Location, error) {
	var result json.RawMessage
	extra := map[string]any{"context": map[string]any{"includeDeclaration": true}}
	if err := c.positionRequest(ctx, "textDocument/references", file, line, column, extra, &result); err != nil {
		return nil, err
	}
	return parseLocations(result)
}

func (c *Client) positionRequest(ctx context.Context, method, file string, line, column int, extra map[string]any, out *json.RawMessage) error {
	if line < 1 || column < 1 {
		return fmt.Errorf("line and column are 1-based and must be positive")
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return err
	}
	params := map[string]any{
		"textDocument": map[string]any{"uri": uriFromPath(abs)},
		"position":     map[string]any{"line": line - 1, "character": column - 1},
	}
	for k, v := range extra {
		params[k] = v
	}
	return c.call(ctx, method, params, out)
}

// Diagnostics opens the file once and waits for the server's next push for it.
// Later calls return the last pushed result without waiting. When nothing has
// been pushed within the timeout the last known result is returned; with no
// result at all the timeout is reported as an error.
func (c *Client) Diagnostics(ctx context.Context, file string) ([]Diagnostic, error) {
	abs, err := filepath.Abs(file)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, err
	}
	key := pathKey(abs)
	wait := make(chan struct{})

	waitCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	c.mu.Lock()
	if entry, ok := c.diags[key]; ok && c.opened[key] {
		c.mu.Unlock()
		return entry.items, nil
	}
	first := !c.opened[key]
	c.opened[key] = true
	c.waiters[key] = append(c.waiters[key], wait)
	c.mu.Unlock()

	if first {
		params := map[string]any{"textDocument": map[string]any{
			"uri":        uriFromPath(abs),
			"languageId": languageID(abs),
			"version":    1,
			"text":       string(data),
		}}
		if err := c.notify(waitCtx, "textDocument/didOpen", params); err != nil {
			c.dropWaiter(key, wait)
			return nil, err
		}
	}

	select {
	case <-wait:
		items, _ := c.diagnostics(key)
		return items, nil
	case <-waitCtx.Done():
		c.dropWaiter(key, wait)
		if items, ok := c.diagnostics(key); ok {
			return items, nil
		}
		return nil, fmt.Errorf("diagnostics for %s: %w", filepath.Base(abs), waitCtx.Err())
	case <-c.done:
		c.dropWaiter(key, wait)
		if items, ok := c.diagnostics(key); ok {
			return items, nil
		}
		return nil, c.failure()
	}
}

func (c *Client) diagnostics(key string) ([]Diagnostic, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.diags[key]
	return entry.items, ok
}

func (c *Client) dropWaiter(key string, wait chan struct{}) {
	c.mu.Lock()
	waits := c.waiters[key]
	for i, w := range waits {
		if w == wait {
			waits = append(waits[:i], waits[i+1:]...)
			break
		}
	}
	if len(waits) == 0 {
		delete(c.waiters, key)
	} else {
		c.waiters[key] = waits
	}
	c.mu.Unlock()
}

func (c *Client) call(ctx context.Context, method string, params any, out any) error {
	if err := c.alive(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	id := c.newID()
	key := strconv.Itoa(id)
	ch := make(chan rpcMessage, 1)
	c.mu.Lock()
	c.pending[key] = ch
	c.mu.Unlock()
	defer c.forget(key)

	callCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	msg := outgoing{JSONRPC: "2.0", ID: json.RawMessage(key), Method: method, Params: params}
	if err := c.write(callCtx, msg); err != nil {
		return err
	}
	select {
	case m := <-ch:
		if m.Error != nil {
			return fmt.Errorf("%s: %s", method, m.Error.Message)
		}
		if out != nil && len(m.Result) > 0 {
			if err := json.Unmarshal(m.Result, out); err != nil {
				return fmt.Errorf("%s: decode result: %w", method, err)
			}
		}
		return nil
	case <-callCtx.Done():
		return fmt.Errorf("%s: %w", method, callCtx.Err())
	case <-c.done:
		if err := c.alive(); err != nil {
			return err
		}
		return fmt.Errorf("%s: connection closed", method)
	}
}

func (c *Client) notify(ctx context.Context, method string, params any) error {
	if err := c.alive(); err != nil {
		return err
	}
	return c.write(ctx, outgoing{JSONRPC: "2.0", Method: method, Params: params})
}

func (c *Client) newID() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nextID++
	return c.nextID
}

func (c *Client) forget(key string) {
	c.mu.Lock()
	delete(c.pending, key)
	c.mu.Unlock()
}

func (c *Client) write(ctx context.Context, msg outgoing) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if conn, ok := c.conn.(interface{ SetWriteDeadline(time.Time) error }); ok {
		deadline, ok := ctx.Deadline()
		if !ok {
			deadline = time.Now().Add(c.timeout)
		}
		if err := conn.SetWriteDeadline(deadline); err == nil {
			defer conn.SetWriteDeadline(time.Time{})
		}
	}
	return writeMessage(c.conn, msg)
}

func (c *Client) alive() error {
	select {
	case <-c.done:
		return c.failure()
	default:
		return nil
	}
}

func (c *Client) failure() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return c.err
	}
	return errors.New("language server connection closed")
}

func (c *Client) fail(err error) {
	c.failOnce.Do(func() {
		c.mu.Lock()
		c.err = err
		pending := c.pending
		c.pending = map[string]chan rpcMessage{}
		c.mu.Unlock()
		for _, ch := range pending {
			ch <- rpcMessage{Error: &rpcError{Message: err.Error()}}
		}
		c.doneOnce.Do(func() { close(c.done) })
	})
}

func (c *Client) readLoop() {
	defer close(c.readerDone)
	for {
		body, err := readMessage(c.br)
		if err != nil {
			c.fail(err)
			return
		}
		var m rpcMessage
		if err := json.Unmarshal(body, &m); err != nil {
			c.fail(fmt.Errorf("malformed message: %w", err))
			return
		}
		if m.Method != "" {
			if len(m.ID) > 0 {
				c.answerServer(m)
				continue
			}
			c.handleNotification(m)
			continue
		}
		c.resolve(m)
	}
}

func (c *Client) answerServer(m rpcMessage) {
	var result any = json.RawMessage("null")
	if m.Method == "workspace/configuration" {
		result = []any{}
	}
	_ = c.write(context.Background(), outgoing{JSONRPC: "2.0", ID: m.ID, Result: result})
}

func (c *Client) handleNotification(m rpcMessage) {
	if m.Method != "textDocument/publishDiagnostics" {
		return
	}
	var p publishDiagnosticsParams
	if err := json.Unmarshal(m.Params, &p); err != nil || p.URI == "" {
		return
	}
	path := pathFromURI(p.URI)
	items := make([]Diagnostic, 0, len(p.Diagnostics))
	for _, d := range p.Diagnostics {
		items = append(items, Diagnostic{
			Path:     path,
			Line:     d.Range.Start.Line + 1,
			Column:   d.Range.Start.Character + 1,
			Severity: severityName(d.Severity),
			Message:  d.Message,
			Source:   d.Source,
		})
	}
	key := pathKey(path)
	c.mu.Lock()
	c.diags[key] = diagEntry{items: items}
	waits := c.waiters[key]
	delete(c.waiters, key)
	c.mu.Unlock()
	for _, wait := range waits {
		close(wait)
	}
}

func (c *Client) resolve(m rpcMessage) {
	key := string(m.ID)
	c.mu.Lock()
	ch := c.pending[key]
	delete(c.pending, key)
	c.mu.Unlock()
	if ch != nil {
		ch <- m
	}
}

func writeMessage(w io.Writer, v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(w, fmt.Sprintf("Content-Length: %d\r\n\r\n", len(body))); err != nil {
		return err
	}
	_, err = w.Write(body)
	return err
}

func readMessage(r *bufio.Reader) ([]byte, error) {
	length := -1
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(name), "Content-Length") {
			n, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil {
				return nil, fmt.Errorf("invalid Content-Length %q", value)
			}
			length = n
		}
	}
	if length < 0 {
		return nil, errors.New("missing Content-Length header")
	}
	if length > maxMessageLength {
		return nil, fmt.Errorf("message too large: %d bytes", length)
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, err
	}
	return body, nil
}

func languageID(path string) string {
	if strings.EqualFold(filepath.Ext(path), ".go") {
		return "go"
	}
	return "plaintext"
}

type streamConn struct {
	r io.ReadCloser
	w io.WriteCloser
}

func (s streamConn) Read(p []byte) (int, error)  { return s.r.Read(p) }
func (s streamConn) Write(p []byte) (int, error) { return s.w.Write(p) }

func (s streamConn) SetWriteDeadline(t time.Time) error {
	if d, ok := s.w.(interface{ SetWriteDeadline(time.Time) error }); ok {
		return d.SetWriteDeadline(t)
	}
	return errors.New("write deadlines are not supported")
}

func (s streamConn) Close() error {
	err := s.r.Close()
	if werr := s.w.Close(); err == nil {
		err = werr
	}
	return err
}
