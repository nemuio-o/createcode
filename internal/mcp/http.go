package mcp

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const defaultTimeout = 30 * time.Second

func timeoutOf(cfg ServerConfig) time.Duration {
	if cfg.TimeoutSeconds > 0 {
		return time.Duration(cfg.TimeoutSeconds) * time.Second
	}
	return defaultTimeout
}

func httpTransport(forSSE bool) *http.Transport {
	t := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
	if forSSE {
		t.ResponseHeaderTimeout = 0
	}
	return t
}

type httpClient struct {
	ctx     context.Context
	url     string
	headers map[string]string
	hc      *http.Client
	timeout time.Duration
	mu      sync.Mutex
	id      int
	session string
	version string
}

func newHTTPClient(ctx context.Context, cfg ServerConfig) *httpClient {
	return &httpClient{
		ctx:     ctx,
		url:     cfg.URL,
		headers: cfg.Headers,
		timeout: timeoutOf(cfg),
		hc:      &http.Client{Transport: httpTransport(false)},
	}
}

func (c *httpClient) Initialize() error {
	res, err := c.call("initialize", map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "createcode", "version": "0.1"},
	}, true)
	if err != nil {
		return err
	}
	var out struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if json.Unmarshal(res, &out) == nil && out.ProtocolVersion != "" {
		c.version = out.ProtocolVersion
	}
	if err := c.notify("notifications/initialized"); err != nil {
		return err
	}
	return nil
}

func (c *httpClient) ListTools() ([]Tool, error) {
	res, err := c.call("tools/list", map[string]any{}, true)
	if err != nil {
		return nil, err
	}
	var out struct {
		Tools []Tool `json:"tools"`
	}
	if err := json.Unmarshal(res, &out); err != nil {
		return nil, err
	}
	return out.Tools, nil
}

func (c *httpClient) CallTool(name string, args json.RawMessage) (string, error) {
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	res, err := c.call("tools/call", map[string]any{"name": name, "arguments": args}, true)
	if err != nil {
		return "", classifyCallError(err)
	}
	out, err := decodeCallResult(res)
	if err != nil {
		return "", classifyCallError(err)
	}
	return out, nil
}

func (c *httpClient) Close() {}

func (c *httpClient) notify(method string) error {
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.ctx, c.timeout)
	defer cancel()
	resp, err := c.do(ctx, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("mcp notify %s: HTTP %d", method, resp.StatusCode)
	}
	return nil
}

func (c *httpClient) call(method string, params any, wantResult bool) (json.RawMessage, error) {
	c.mu.Lock()
	c.id++
	id := c.id
	c.mu.Unlock()

	req, err := json.Marshal(rpcRequest{JSONRPC: "2.0", ID: id, Method: method, Params: params})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(c.ctx, c.timeout)
	defer cancel()
	resp, err := c.do(ctx, req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if resp.StatusCode == http.StatusForbidden {
			return nil, fmt.Errorf("mcp %s: HTTP %d (access denied)", method, resp.StatusCode)
		}
		return nil, fmt.Errorf("mcp %s: HTTP %d: %s", method, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	if id := resp.Header.Get("Mcp-Session-Id"); id != "" {
		c.mu.Lock()
		c.session = id
		c.mu.Unlock()
	}
	ct := resp.Header.Get("Content-Type")
	if strings.Contains(ct, "text/event-stream") {
		return readSSEResult(resp.Body, id)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	var out rpcResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("mcp %s: invalid JSON response", method)
	}
	if out.Error != nil {
		return nil, fmt.Errorf("mcp error %d: %s", out.Error.Code, out.Error.Message)
	}
	if out.ID != nil && *out.ID != id {
		return nil, fmt.Errorf("mcp %s: response id %d does not match request %d", method, *out.ID, id)
	}
	return out.Result, nil
}

func (c *httpClient) post(ctx context.Context, body []byte) (*http.Response, error) {
	return c.postBearer(ctx, body, savedAccessToken(c.url))
}

func (c *httpClient) postBearer(ctx context.Context, body []byte, token string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	c.mu.Lock()
	if c.session != "" {
		req.Header.Set("Mcp-Session-Id", c.session)
	}
	if c.version != "" {
		req.Header.Set("MCP-Protocol-Version", c.version)
	}
	c.mu.Unlock()
	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	return c.hc.Do(req)
}

// do retries a 401 once with a saved or refreshed bearer token. The transport
// never opens a browser; an operator prompt belongs to the caller.
func (c *httpClient) do(ctx context.Context, body []byte) (*http.Response, error) {
	resp, err := c.post(ctx, body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusUnauthorized {
		return resp, nil
	}
	meta := resourceMetadataFromHeader(resp.Header.Get("WWW-Authenticate"))
	resp.Body.Close()
	token, err := oauthTokenForResource(ctx, c.url, meta)
	if err != nil {
		return nil, err
	}
	retry, err := c.postBearer(ctx, body, token)
	if err != nil {
		return nil, err
	}
	if retry.StatusCode == http.StatusUnauthorized {
		if m := resourceMetadataFromHeader(retry.Header.Get("WWW-Authenticate")); m != "" {
			meta = m
		}
		retry.Body.Close()
		return nil, &ErrOAuthRequired{ResourceMetadataURL: meta}
	}
	return retry, nil
}

// readSSEResult reads events until the response for id arrives. Notifications
// and unrelated requests are skipped.
func readSSEResult(r io.Reader, id int) (json.RawMessage, error) {
	var data []string
	flush := func() (json.RawMessage, error, bool) {
		if len(data) == 0 {
			return nil, nil, false
		}
		raw := strings.Join(data, "\n")
		data = data[:0]
		var resp rpcResponse
		if json.Unmarshal([]byte(raw), &resp) != nil {
			return nil, nil, false
		}
		if resp.ID != nil && *resp.ID == id {
			if resp.Error != nil {
				return nil, fmt.Errorf("mcp error %d: %s", resp.Error.Code, resp.Error.Message), true
			}
			return resp.Result, nil, true
		}
		return nil, nil, false
	}
	br := newLineReader(r)
	for {
		line, err := br.readLine()
		if err != nil {
			if res, resErr, ok := flush(); ok {
				return res, resErr
			}
			return nil, fmt.Errorf("mcp: event stream ended before response: %w", err)
		}
		if line == "" {
			if res, resErr, ok := flush(); ok {
				return res, resErr
			}
			continue
		}
		if strings.HasPrefix(line, "data:") {
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
}

// lineReader reads CRLF/LF terminated lines of arbitrary length.
type lineReader struct {
	r   io.Reader
	buf []byte
}

func newLineReader(r io.Reader) *lineReader { return &lineReader{r: r} }

func (l *lineReader) readLine() (string, error) {
	for {
		if i := strings.IndexByte(string(l.buf), '\n'); i >= 0 {
			line := string(l.buf[:i])
			l.buf = l.buf[i+1:]
			return strings.TrimSuffix(line, "\r"), nil
		}
		chunk := make([]byte, 32*1024)
		n, err := l.r.Read(chunk)
		if n > 0 {
			l.buf = append(l.buf, chunk[:n]...)
			continue
		}
		if err != nil {
			if len(l.buf) > 0 {
				line := string(l.buf)
				l.buf = nil
				return strings.TrimSuffix(line, "\r"), nil
			}
			return "", err
		}
	}
}

// sseClient implements the legacy HTTP+SSE transport: a GET stream carries
// responses while POSTs go to the endpoint announced by the stream.
type sseClient struct {
	ctx      context.Context
	cancel   context.CancelFunc
	endpoint string
	resource string
	headers  map[string]string
	hc       *http.Client
	timeout  time.Duration
	mu       sync.Mutex
	id       int
	pending  map[int]chan rpcResponse
	ready    chan struct{}
	initErr  error
	once     sync.Once
}

func newSSEClient(ctx context.Context, cfg ServerConfig) *sseClient {
	ctx, cancel := context.WithCancel(ctx)
	return &sseClient{
		ctx:      ctx,
		cancel:   cancel,
		endpoint: cfg.URL,
		resource: cfg.URL,
		headers:  cfg.Headers,
		timeout:  timeoutOf(cfg),
		hc:       &http.Client{Transport: httpTransport(true)},
		pending:  map[int]chan rpcResponse{},
		ready:    make(chan struct{}),
	}
}

func (c *sseClient) Initialize() error {
	if err := c.ensure(); err != nil {
		return err
	}
	if _, err := c.call("initialize", map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "createcode", "version": "0.1"},
	}); err != nil {
		return err
	}
	return c.notify("notifications/initialized")
}

func (c *sseClient) ListTools() ([]Tool, error) {
	res, err := c.call("tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var out struct {
		Tools []Tool `json:"tools"`
	}
	if err := json.Unmarshal(res, &out); err != nil {
		return nil, err
	}
	return out.Tools, nil
}

func (c *sseClient) CallTool(name string, args json.RawMessage) (string, error) {
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	res, err := c.call("tools/call", map[string]any{"name": name, "arguments": args})
	if err != nil {
		return "", classifyCallError(err)
	}
	out, err := decodeCallResult(res)
	if err != nil {
		return "", classifyCallError(err)
	}
	return out, nil
}

func (c *sseClient) Close() { c.cancel() }

func (c *sseClient) ensure() error {
	c.once.Do(func() { go c.stream() })
	select {
	case <-c.ready:
		return c.initErr
	case <-c.ctx.Done():
		return c.ctx.Err()
	}
}

func (c *sseClient) signal(err error) {
	c.initErr = err
	close(c.ready)
}

func (c *sseClient) stream() {
	req, err := http.NewRequestWithContext(c.ctx, http.MethodGet, c.endpoint, nil)
	if err != nil {
		c.signal(err)
		return
	}
	req.Header.Set("Accept", "text/event-stream")
	if token := savedAccessToken(c.resource); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		c.signal(err)
		return
	}
	if resp.StatusCode == http.StatusUnauthorized {
		meta := resourceMetadataFromHeader(resp.Header.Get("WWW-Authenticate"))
		resp.Body.Close()
		token, tokenErr := oauthTokenForResource(c.ctx, c.resource, meta)
		if tokenErr != nil {
			c.signal(tokenErr)
			return
		}
		req2 := req.Clone(c.ctx)
		req2.Header.Set("Authorization", "Bearer "+token)
		resp, err = c.hc.Do(req2)
		if err != nil {
			c.signal(err)
			return
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusUnauthorized {
			c.signal(&ErrOAuthRequired{ResourceMetadataURL: resourceMetadataFromHeader(resp.Header.Get("WWW-Authenticate"))})
			return
		}
		c.signal(fmt.Errorf("mcp SSE: HTTP %d", resp.StatusCode))
		return
	}
	br := newLineReader(resp.Body)
	var data []string
	event := ""
	signaled := false
	dispatch := func() {
		if len(data) == 0 {
			return
		}
		raw := strings.Join(data, "\n")
		data = data[:0]
		if event == "endpoint" {
			if u, err := resolveEndpoint(c.endpoint, raw); err == nil {
				c.mu.Lock()
				c.endpoint = u
				c.mu.Unlock()
				if !signaled {
					signaled = true
					c.signal(nil)
				}
			}
			return
		}
		var resp rpcResponse
		if json.Unmarshal([]byte(raw), &resp) != nil || resp.ID == nil {
			return
		}
		c.mu.Lock()
		ch := c.pending[*resp.ID]
		delete(c.pending, *resp.ID)
		c.mu.Unlock()
		if ch != nil {
			ch <- resp
		}
	}
	for {
		line, err := br.readLine()
		if err != nil {
			if !signaled {
				c.signal(fmt.Errorf("mcp SSE: stream ended before endpoint: %w", err))
			}
			return
		}
		switch {
		case line == "":
			dispatch()
			event = ""
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
}

func resolveEndpoint(base, raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", err
	}
	if u.IsAbs() {
		return u.String(), nil
	}
	b, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	return b.ResolveReference(u).String(), nil
}

func (c *sseClient) notify(method string) error {
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method})
	if err != nil {
		return err
	}
	return c.post(body)
}

func (c *sseClient) call(method string, params any) (json.RawMessage, error) {
	if err := c.ensure(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.id++
	id := c.id
	ch := make(chan rpcResponse, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	req, err := json.Marshal(rpcRequest{JSONRPC: "2.0", ID: id, Method: method, Params: params})
	if err != nil {
		return nil, err
	}
	if err := c.post(req); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, err
	}
	select {
	case resp := <-ch:
		if resp.Error != nil {
			return nil, fmt.Errorf("mcp error %d: %s", resp.Error.Code, resp.Error.Message)
		}
		return resp.Result, nil
	case <-time.After(c.timeout):
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, fmt.Errorf("mcp %s: timed out after %s", method, c.timeout)
	case <-c.ctx.Done():
		return nil, c.ctx.Err()
	}
}

func (c *sseClient) post(body []byte) error {
	c.mu.Lock()
	endpoint := c.endpoint
	c.mu.Unlock()
	ctx, cancel := context.WithTimeout(c.ctx, c.timeout)
	defer cancel()
	resp, err := c.postBearer(ctx, endpoint, body, savedAccessToken(c.resource))
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		meta := resourceMetadataFromHeader(resp.Header.Get("WWW-Authenticate"))
		resp.Body.Close()
		token, tokenErr := oauthTokenForResource(ctx, c.resource, meta)
		if tokenErr != nil {
			return tokenErr
		}
		resp, err = c.postBearer(ctx, endpoint, body, token)
		if err != nil {
			return err
		}
		if resp.StatusCode == http.StatusUnauthorized {
			if m := resourceMetadataFromHeader(resp.Header.Get("WWW-Authenticate")); m != "" {
				meta = m
			}
			resp.Body.Close()
			return &ErrOAuthRequired{ResourceMetadataURL: meta}
		}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("mcp SSE post: HTTP %d", resp.StatusCode)
	}
	return nil
}

func (c *sseClient) postBearer(ctx context.Context, endpoint string, body []byte, token string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	return c.hc.Do(req)
}
