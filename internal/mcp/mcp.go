// Package mcp is a minimal Model Context Protocol client supporting stdio and
// remote (Streamable HTTP / legacy SSE) transports.
package mcp

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type ServerConfig struct {
	// Type is "stdio", "http" or "sse". Empty means stdio when Command is set.
	Type string `json:"type,omitempty"`
	// Command/Args/Env configure a stdio server.
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	// URL/Headers configure a remote server.
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	// TimeoutSeconds bounds one request; 0 uses the default.
	TimeoutSeconds int `json:"timeout,omitempty"`
	// Approval is "ask" (default) or "never" for native tool calls.
	Approval string `json:"approval,omitempty"`
	// Disabled turns a server off without deleting its definition.
	Disabled bool `json:"disabled,omitempty"`
	// Trusted must be set for a server to run. It defaults to false so an
	// extension runs only after an explicit opt-in.
	Trusted bool `json:"trusted,omitempty"`
	// Source records where the definition came from; it is derived on load and
	// never serialized into a config file.
	Source string `json:"-"`
	// Raw* keep the unresolved values for display, so a settings view never
	// echoes the expanded secret or token.
	RawCommand string            `json:"-"`
	RawArgs    []string          `json:"-"`
	RawURL     string            `json:"-"`
	RawEnv     map[string]string `json:"-"`
	RawHeaders map[string]string `json:"-"`
}

// ErrOutcomeUnknown marks a tools/call whose transport ended before a
// trustworthy result was received.
var ErrOutcomeUnknown = errors.New("mcp tool outcome is unknown")

func classifyCallError(err error) error {
	if err == nil || strings.HasPrefix(err.Error(), "mcp error ") {
		return err
	}
	return fmt.Errorf("%w: %v", ErrOutcomeUnknown, err)
}

// Source* identify where a server definition was read from.
const (
	SourceCreateCode    = "createcode"
	SourceCreateCodeGen = "createcode-user"
	SourceClaudeProject = "claude-project"
	SourceClaudeUser    = "claude-user"
	SourceClaudeDesktop = "claude-desktop"
	SourceOpencode      = "opencode"
	SourcePlugin        = "plugin"
)

type Config struct {
	Servers map[string]ServerConfig `json:"servers"`
}

// Entry is a configured server with its resolved lifecycle/trust state.
type Entry struct {
	Name    string
	Config  ServerConfig
	Source  string
	Enabled bool
	Trusted bool
}

// Runnable reports whether the server may be started: it must be enabled and
// trusted, so an extension only runs after an explicit opt-in.
func (e Entry) Runnable() error {
	if !e.Enabled {
		return fmt.Errorf("MCP server %q is disabled", e.Name)
	}
	if !e.Trusted {
		return fmt.Errorf("MCP server %q (%s) is not trusted; enable it in the MCP settings to allow it", e.Name, e.Source)
	}
	return nil
}

// Transport returns the normalized transport for the entry.
func (e Entry) Transport() string {
	return transportOf(e.Config)
}

// Entries returns the configured servers sorted by name with their state.
func Entries(cfg Config) []Entry {
	names := make([]string, 0, len(cfg.Servers))
	for n := range cfg.Servers {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]Entry, 0, len(names))
	for _, n := range names {
		e, _ := cfg.Lookup(n)
		out = append(out, e)
	}
	return out
}

// Lookup returns the entry for name, if configured.
func (c Config) Lookup(name string) (Entry, bool) {
	sc, ok := c.Servers[name]
	if !ok {
		return Entry{}, false
	}
	return Entry{Name: name, Config: sc, Source: sc.Source, Enabled: !sc.Disabled, Trusted: sc.Trusted}, true
}

// LoadConfig reads <root>/.createcode/mcp.json.
func LoadConfig(root string) Config {
	cfg := loadConfigFile(configPath(root))
	for name, sc := range cfg.Servers {
		sc.Source = SourceCreateCode
		cfg.Servers[name] = sc
	}
	return cfg
}

func loadConfigFile(path string) Config {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}
	}
	var cfg Config
	if json.Unmarshal(data, &cfg) != nil {
		return Config{}
	}
	return cfg
}

func configPath(root string) string {
	return filepath.Join(root, ".createcode", "mcp.json")
}

// SaveConfig atomically writes cfg to <root>/.createcode/mcp.json.
func SaveConfig(root string, cfg Config) error {
	return saveConfigFile(configPath(root), cfg)
}

func saveConfigFile(path string, cfg Config) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFileAtomic(path, data)
}

// writeFileAtomic writes data to a temporary file in the destination directory
// and renames it over path, so an interrupted write leaves the previous file
// intact.
func writeFileAtomic(path string, data []byte) error {
	return writeFileAtomicWith(path, data, os.Rename)
}

func writeFileAtomicWith(path string, data []byte, rename func(string, string) error) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "mcp-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := rename(name, path); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

func configPathForSource(root, source string) (string, error) {
	switch source {
	case SourceCreateCode:
		return configPath(root), nil
	case SourceCreateCodeGen:
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, ".createcode", "mcp.json"), nil
	default:
		return "", fmt.Errorf("MCP server source %q has no writable config", source)
	}
}

// configMu serializes the read-modify-write cycles inside this process. File
// locks extend that to the CLI and a running daemon.
var configMu sync.Mutex

// withConfigLock serializes writes to the target config file(s) and the
// per-workspace trust file. Config locks are taken in sorted path order before
// the trust lock, so callers that write different files but share one of them
// cannot deadlock. Keying the lock by the config path (not the workspace root)
// makes concurrent writes to ~/.createcode/mcp.json from different workspaces
// exclude each other.
func withConfigLock(root string, configPaths []string, fn func() error) error {
	configMu.Lock()
	defer configMu.Unlock()

	seen := map[string]bool{}
	paths := make([]string, 0, len(configPaths))
	for _, p := range configPaths {
		if p == "" {
			continue
		}
		p = canonicalLockPath(p)
		if seen[p] {
			continue
		}
		seen[p] = true
		paths = append(paths, p)
	}
	sort.Strings(paths)

	var unlocks []func()
	defer func() {
		for i := len(unlocks) - 1; i >= 0; i-- {
			unlocks[i]()
		}
	}()
	for _, p := range paths {
		unlock, err := acquireFileLock(p, 0o755)
		if err != nil {
			return err
		}
		unlocks = append(unlocks, unlock)
	}
	unlock, err := acquireTrustLock(root)
	if err != nil {
		return err
	}
	unlocks = append(unlocks, unlock)
	return fn()
}

// canonicalLockPath resolves links so two spellings of the same destination
// contend on one lock file. The target may not exist yet, so fall back to
// resolving its directory.
func canonicalLockPath(path string) string {
	path = filepath.Clean(path)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	if resolved, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		return filepath.Join(resolved, filepath.Base(path))
	}
	return path
}

func acquireTrustLock(root string) (func(), error) {
	path, err := trustPath(root)
	if err != nil {
		return nil, err
	}
	return acquireFileLock(path, 0o700)
}

func acquireFileLock(path string, dirPerm os.FileMode) (func(), error) {
	lock := path + ".lock"
	if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		token, err := lockToken()
		if err != nil {
			return nil, err
		}
		f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			if _, err := f.WriteString(token); err != nil {
				f.Close()
				_ = os.Remove(lock)
				return nil, err
			}
			if err := f.Close(); err != nil {
				_ = os.Remove(lock)
				return nil, err
			}
			stop := make(chan struct{})
			go refreshLock(lock, token, stop)
			var once sync.Once
			return func() {
				once.Do(func() {
					close(stop)
					// Only remove our own lock: another owner may have taken
					// over after a stale-lock eviction.
					if data, err := os.ReadFile(lock); err == nil && strings.TrimSpace(string(data)) == token {
						_ = os.Remove(lock)
					}
				})
			}, nil
		}
		if !os.IsExist(err) {
			return nil, err
		}
		// A live holder refreshes the mtime, so an old mtime means a crashed
		// process rather than a slow one.
		if info, statErr := os.Stat(lock); statErr == nil && time.Since(info.ModTime()) > 15*time.Second {
			_ = os.Remove(lock)
			continue
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("MCP config is busy; retry")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func lockToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func refreshLock(lock, token string, stop <-chan struct{}) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			data, err := os.ReadFile(lock)
			if err != nil || strings.TrimSpace(string(data)) != token {
				return
			}
			now := time.Now()
			_ = os.Chtimes(lock, now, now)
		}
	}
}

// SetEnabled enables or disables a configured server and persists the change
// to the file that owns the definition.
func SetEnabled(root, source, name string, enabled bool) error {
	configPath, err := configPathForSource(root, source)
	if err != nil {
		return err
	}
	return withConfigLock(root, []string{configPath}, func() error {
		return setFlag(root, source, name, func(sc *ServerConfig) { sc.Disabled = !enabled })
	})
}

// DefinitionDigest binds one server definition to its executable content. The
// display-only, trust and disabled fields are excluded; everything that changes
// what the process runs or where it connects is included.
func DefinitionDigest(sc ServerConfig) string {
	command := sc.Command
	if sc.RawCommand != "" {
		command = sc.RawCommand
	}
	args := sc.Args
	if sc.RawArgs != nil {
		args = sc.RawArgs
	}
	url := sc.URL
	if sc.RawURL != "" {
		url = sc.RawURL
	}
	// JSON distinguishes null from [] and {}; the config writer omits empty
	// values, so canonicalize here or a single toggle would change the digest.
	if args == nil {
		args = []string{}
	}
	env := sc.Env
	if sc.RawEnv != nil {
		env = sc.RawEnv
	}
	if env == nil {
		env = map[string]string{}
	}
	headers := sc.Headers
	if sc.RawHeaders != nil {
		headers = sc.RawHeaders
	}
	if headers == nil {
		headers = map[string]string{}
	}
	payload := struct {
		Type           string            `json:"type"`
		Command        string            `json:"command"`
		Args           []string          `json:"args"`
		Env            map[string]string `json:"env"`
		URL            string            `json:"url"`
		Headers        map[string]string `json:"headers"`
		TimeoutSeconds int               `json:"timeout"`
		Approval       string            `json:"approval"`
	}{
		Type:           sc.Type,
		Command:        command,
		Args:           args,
		Env:            env,
		URL:            url,
		Headers:        headers,
		TimeoutSeconds: sc.TimeoutSeconds,
		Approval:       sc.Approval,
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ErrDefinitionChanged means the server definition no longer matches the
// digest the caller approved, so the grant was not recorded.
var ErrDefinitionChanged = errors.New("MCP server definition changed")

// SetTrusted marks a configured server trusted (or not) without a
// caller-supplied digest.
func SetTrusted(root, source, name string, trusted bool) error {
	return SetTrustedExpected(root, source, name, trusted, "")
}

// SetTrustedExpected is SetTrusted with an optional digest of the definition
// the caller saw. A non-empty mismatch aborts the grant under the lock, so a
// definition edited between a read and this call is never approved blind. Only
// the user-owned config may store the flag inline; every other definition
// trusts through the user allowlist, bound to the digest of its current
// definition so a later edit (a git pull, a replaced plugin) revokes the grant.
func SetTrustedExpected(root, source, name string, trusted bool, expectedDigest string) error {
	var configPaths []string
	if path, err := configPathForSource(root, source); err == nil {
		configPaths = append(configPaths, path)
	}
	if !trusted {
		// Untrusting also clears an inline flag in the user-owned config, which
		// may belong to a different source than the definition being revoked.
		if path, err := configPathForSource(root, SourceCreateCodeGen); err == nil {
			configPaths = append(configPaths, path)
		}
	}
	return withConfigLock(root, configPaths, func() error {
		tl, err := loadTrustStrict(root)
		if err != nil {
			return err
		}
		if !trusted {
			if source == SourceCreateCode {
				if _, ok := rawServer(root, source, name); !ok {
					return fmt.Errorf("unknown MCP server %q", name)
				}
			}
			// The allowlist may hold an entry under another source for the same
			// name; drop them all first so a failed inline clear cannot leave the
			// name trusted through a stale entry.
			if err := tl.Remove(root, name); err != nil {
				return err
			}
			return clearInlineTrust(root, name)
		}
		raw, ok := rawServer(root, source, name)
		if !ok {
			return fmt.Errorf("unknown MCP server %q", name)
		}
		digest := DefinitionDigest(raw)
		if expectedDigest != "" && digest != expectedDigest {
			return ErrDefinitionChanged
		}
		if source == SourceCreateCodeGen {
			if err := setFlag(root, source, name, func(sc *ServerConfig) { sc.Trusted = true }); err != nil {
				return err
			}
		}
		return tl.Set(root, source, name, true, digest)
	})
}

// clearInlineTrust drops the user-owned inline trust flag for name. It is a
// no-op when the user config does not define the server; a corrupt or
// unreadable file is reported instead of being overwritten.
func clearInlineTrust(root, name string) error {
	path, err := configPathForSource(root, SourceCreateCodeGen)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return err
	}
	sc, ok := cfg.Servers[name]
	if !ok || !sc.Trusted {
		return nil
	}
	sc.Trusted = false
	cfg.Servers[name] = sc
	return saveConfigFile(path, cfg)
}

func setFlag(root, source, name string, mutate func(*ServerConfig)) error {
	path, err := configPathForSource(root, source)
	if err != nil {
		return err
	}
	cfg := loadConfigFile(path)
	sc, ok := cfg.Servers[name]
	if !ok {
		return fmt.Errorf("unknown MCP server %q", name)
	}
	mutate(&sc)
	cfg.Servers[name] = sc
	return saveConfigFile(path, cfg)
}

type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// Session is one initialized-or-initializable connection to an MCP server.
type Session interface {
	Initialize() error
	ListTools() ([]Tool, error)
	CallTool(name string, args json.RawMessage) (string, error)
	Close()
}

// Client is a single stdio MCP server connection.
type Client struct {
	ctx context.Context
	cmd *exec.Cmd
	in  io.WriteCloser
	out *bufio.Reader
	mu  sync.Mutex
	id  int
}

// Start opens a session for cfg using its transport.
func Start(ctx context.Context, cfg ServerConfig) (Session, error) {
	switch transportOf(cfg) {
	case "stdio":
		return startStdio(ctx, cfg)
	case "http":
		return newHTTPClient(ctx, cfg), nil
	case "sse":
		return newSSEClient(ctx, cfg), nil
	}
	return nil, fmt.Errorf("unsupported MCP transport %q", cfg.Type)
}

func transportOf(cfg ServerConfig) string {
	t := strings.ToLower(strings.TrimSpace(cfg.Type))
	switch t {
	case "", "stdio":
		if cfg.Command != "" {
			return "stdio"
		}
		return "invalid"
	case "streamable-http", "streamablehttp":
		return "http"
	case "http", "sse":
		return t
	}
	return "invalid"
}

func startStdio(ctx context.Context, cfg ServerConfig) (*Client, error) {
	if cfg.Command == "" {
		return nil, fmt.Errorf("mcp server command is empty")
	}
	cmd := exec.CommandContext(ctx, cfg.Command, cfg.Args...)
	if len(cfg.Env) > 0 {
		cmd.Env = os.Environ()
		for k, v := range cfg.Env {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		_ = in.Close()
		return nil, err
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		_ = in.Close()
		_ = out.Close()
		return nil, err
	}
	return &Client{ctx: ctx, cmd: cmd, in: in, out: bufio.NewReader(out)}, nil
}

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *int            `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (c *Client) call(method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.id++
	id := c.id
	req, err := json.Marshal(rpcRequest{JSONRPC: "2.0", ID: id, Method: method, Params: params})
	if err != nil {
		return nil, err
	}
	if _, err := c.in.Write(append(req, '\n')); err != nil {
		return nil, err
	}
	for {
		if err := c.ctx.Err(); err != nil {
			return nil, err
		}
		line, err := c.out.ReadBytes('\n')
		if err != nil {
			return nil, fmt.Errorf("mcp read: %w", err)
		}
		var resp rpcResponse
		if json.Unmarshal(line, &resp) != nil {
			continue
		}
		if resp.ID == nil || *resp.ID != id {
			continue // notification or unrelated message
		}
		if resp.Error != nil {
			return nil, fmt.Errorf("mcp error %d: %s", resp.Error.Code, resp.Error.Message)
		}
		return resp.Result, nil
	}
}

func (c *Client) notify(method string) {
	req, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method})
	_, _ = c.in.Write(append(req, '\n'))
}

func (c *Client) Initialize() error {
	_, err := c.call("initialize", map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "createcode", "version": "0.1"},
	})
	if err != nil {
		return err
	}
	c.notify("notifications/initialized")
	return nil
}

func (c *Client) ListTools() ([]Tool, error) {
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

func (c *Client) CallTool(name string, args json.RawMessage) (string, error) {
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

func decodeCallResult(res json.RawMessage) (string, error) {
	var out struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(res, &out); err != nil {
		return "", err
	}
	var sb strings.Builder
	for _, part := range out.Content {
		if part.Type == "text" {
			sb.WriteString(part.Text)
		}
	}
	return sb.String(), nil
}

func (c *Client) Close() {
	if c.in != nil {
		_ = c.in.Close()
	}
	if c.cmd != nil && c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
		_, _ = c.cmd.Process.Wait()
	}
}
