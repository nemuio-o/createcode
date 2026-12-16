package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os/exec"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/mcp"
	"github.com/nemuio-o/createcode/internal/tool"
)

const (
	maxMCPArgs              = 64
	maxMCPEnv               = 32
	maxMCPHeaders           = 16
	maxMCPDisabledTools     = 500
	maxMCPDisabledToolsName = 128
	maxMCPCheckDescription  = 300
	mcpCheckTimeout         = 30 * time.Second
)

type mcpCreateInput struct {
	Name    string            `json:"name"`
	URL     string            `json:"url"`
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Headers map[string]string `json:"headers"`
	Env     map[string]string `json:"env"`
}

type mcpSecretValue struct {
	kind  string
	key   string
	value string
}

func containsControlString(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func validMCPHeaderName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for _, r := range name {
		if !mcpTokenChar(r) {
			return false
		}
	}
	switch strings.ToLower(name) {
	case "host", "content-length", "transfer-encoding", "connection":
		return false
	}
	return true
}

func mcpTokenChar(r rune) bool {
	if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
		return true
	}
	return strings.ContainsRune("!#$%&'*+-.^_`|~", r)
}

func validMCPName(name string) error {
	if n := utf8.RuneCountInString(name); n < 1 || n > 64 {
		return errors.New("name must be 1 to 64 characters")
	}
	switch strings.ToLower(name) {
	case "auth", "check", ".", "..":
		return errors.New("this name is reserved; choose another")
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == ' ', r == '_', r == '.', r == '-':
		default:
			return errors.New("name may contain only letters, digits, space, _, . and -")
		}
	}
	return nil
}

func validMCPEnvKey(name string) bool {
	if strings.TrimSpace(name) == "" || containsControlString(name) {
		return false
	}
	return !strings.ContainsAny(name, "=\x00\r\n")
}

func validateMCPURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() || u.Hostname() == "" {
		return errors.New("url must be an absolute HTTP or HTTPS URL with a host")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return errors.New("url must use http or https")
	}
	if u.User != nil {
		return errors.New("url must not contain credentials")
	}
	if u.Fragment != "" || strings.Contains(raw, "#") {
		return errors.New("url must not contain a fragment")
	}
	if scheme == "http" && !config.PlainHTTPAllowed(raw) {
		return errors.New("plain http is allowed only for local addresses")
	}
	return nil
}

func sortedMapKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func validateSecretValue(value string) error {
	if strings.TrimSpace(value) == "" {
		return errors.New("header and env values must not be empty")
	}
	if containsControlString(value) {
		return errors.New("values must not contain control characters")
	}
	return nil
}

func buildManagedServer(in mcpCreateInput) (string, mcp.ServerConfig, []mcpSecretValue, error) {
	if containsControlString(in.Name) {
		return "", mcp.ServerConfig{}, nil, errors.New("name must not contain control characters")
	}
	if containsControlString(in.URL) {
		return "", mcp.ServerConfig{}, nil, errors.New("url must not contain control characters")
	}
	if containsControlString(in.Command) {
		return "", mcp.ServerConfig{}, nil, errors.New("command must not contain control characters")
	}
	for _, arg := range in.Args {
		if containsControlString(arg) {
			return "", mcp.ServerConfig{}, nil, errors.New("args must not contain control characters")
		}
	}
	for _, key := range sortedMapKeys(in.Headers) {
		if containsControlString(key) || containsControlString(in.Headers[key]) {
			return "", mcp.ServerConfig{}, nil, errors.New("headers must not contain control characters")
		}
	}
	for _, key := range sortedMapKeys(in.Env) {
		if containsControlString(key) || containsControlString(in.Env[key]) {
			return "", mcp.ServerConfig{}, nil, errors.New("env must not contain control characters")
		}
	}

	name := strings.TrimSpace(in.Name)
	if err := validMCPName(name); err != nil {
		return "", mcp.ServerConfig{}, nil, err
	}
	rawURL := strings.TrimSpace(in.URL)
	command := strings.TrimSpace(in.Command)
	if rawURL != "" && command != "" {
		return "", mcp.ServerConfig{}, nil, errors.New("url and command are mutually exclusive")
	}
	if rawURL == "" && command == "" {
		return "", mcp.ServerConfig{}, nil, errors.New("one of url or command is required")
	}

	if rawURL != "" {
		if err := validateMCPURL(rawURL); err != nil {
			return "", mcp.ServerConfig{}, nil, err
		}
		if len(in.Args) > 0 {
			return "", mcp.ServerConfig{}, nil, errors.New("args require command")
		}
		if len(in.Env) > 0 {
			return "", mcp.ServerConfig{}, nil, errors.New("env requires command")
		}
		if len(in.Headers) > maxMCPHeaders {
			return "", mcp.ServerConfig{}, nil, fmt.Errorf("at most %d headers are allowed", maxMCPHeaders)
		}
		names := make([]string, 0, len(in.Headers))
		secrets := make([]mcpSecretValue, 0, len(in.Headers))
		for _, key := range sortedMapKeys(in.Headers) {
			if !validMCPHeaderName(key) {
				return "", mcp.ServerConfig{}, nil, fmt.Errorf("invalid header name %q", key)
			}
			if err := validateSecretValue(in.Headers[key]); err != nil {
				return "", mcp.ServerConfig{}, nil, err
			}
			names = append(names, key)
			secrets = append(secrets, mcpSecretValue{kind: "header", key: key, value: in.Headers[key]})
		}
		sc := mcp.ServerConfig{Type: "http", URL: rawURL}
		if len(names) > 0 {
			sc.SecretHeaders = names
		}
		return name, sc, secrets, nil
	}

	if len(in.Headers) > 0 {
		return "", mcp.ServerConfig{}, nil, errors.New("headers require url")
	}
	if len(in.Args) > maxMCPArgs {
		return "", mcp.ServerConfig{}, nil, fmt.Errorf("at most %d args are allowed", maxMCPArgs)
	}
	if len(in.Env) > maxMCPEnv {
		return "", mcp.ServerConfig{}, nil, fmt.Errorf("at most %d env entries are allowed", maxMCPEnv)
	}
	names := make([]string, 0, len(in.Env))
	secrets := make([]mcpSecretValue, 0, len(in.Env))
	for _, key := range sortedMapKeys(in.Env) {
		if !validMCPEnvKey(key) {
			return "", mcp.ServerConfig{}, nil, fmt.Errorf("invalid environment variable name %q", key)
		}
		if err := validateSecretValue(in.Env[key]); err != nil {
			return "", mcp.ServerConfig{}, nil, err
		}
		names = append(names, key)
		secrets = append(secrets, mcpSecretValue{kind: "env", key: key, value: in.Env[key]})
	}
	sc := mcp.ServerConfig{
		Command: command,
		Args:    append([]string(nil), in.Args...),
	}
	if len(names) > 0 {
		sc.SecretEnv = names
	}
	return name, sc, secrets, nil
}

func (s *server) createMCP(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var input mcpCreateInput
	if !decodeSingleJSONObject(w, r, 64<<10, "invalid MCP server", "provide name and one of url or command", &input) {
		return
	}
	name, sc, secrets, err := buildManagedServer(input)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid MCP server", err.Error())
		return
	}
	if len(secrets) > 0 && !secureCredentialTransport(s, r) {
		writeProblem(w, http.StatusBadRequest, "secure connection required", "MCP credentials may be submitted only over local IPC, loopback HTTP, or HTTPS")
		return
	}
	root := workspaceRoot(r)
	if _, exists := mcp.Resolve(root).Config.Lookup(name); exists {
		writeProblem(w, http.StatusConflict, "server already exists", "an MCP server named "+name+" already exists")
		return
	}
	refs := make([]string, 0, len(secrets))
	for _, secret := range secrets {
		ref := mcp.SecretRef(name, secret.kind, secret.key)
		if _, err := config.ReplaceSecretKey(ref, secret.value); err != nil {
			removeMCPSecrets(refs)
			writeProblem(w, http.StatusInternalServerError, "secret not saved", "an MCP credential could not be saved")
			return
		}
		refs = append(refs, ref)
	}
	if err := mcp.AddManagedUserServer(root, name, sc); err != nil {
		removeMCPSecrets(refs)
		if errors.Is(err, mcp.ErrServerExists) {
			writeProblem(w, http.StatusConflict, "server already exists", "an MCP server named "+name+" already exists")
			return
		}
		writeProblem(w, http.StatusInternalServerError, "server not added", "the MCP server could not be saved")
		return
	}
	digest := mcp.DefinitionDigest(sc)
	if err := mcp.SetTrustedExpected(root, mcp.SourceCreateCodeGen, name, true, digest); err != nil {
		removeMCPSecrets(refs)
		_, _ = mcp.RemoveServer(root, name, mcp.ScopeUser)
		_ = mcp.ForgetTrust(root, mcp.SourceCreateCodeGen, name)
		writeProblem(w, http.StatusInternalServerError, "server not trusted", "the MCP server could not be trusted")
		return
	}
	tool.RefreshMCPTools()
	updated, ok := mcp.Resolve(root).Config.Lookup(name)
	if !ok {
		writeProblem(w, http.StatusInternalServerError, "server not found", "the MCP server could not be read back")
		return
	}
	writeJSON(w, http.StatusCreated, mcpServerView(updated))
}

func removeMCPSecrets(refs []string) {
	for _, ref := range refs {
		_, _ = config.RemoveSecretKeys(ref, 0)
	}
}

func (s *server) handleMCPItem(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		w.Header().Set("Allow", http.MethodDelete)
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use DELETE")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	name := strings.TrimSpace(r.PathValue("name"))
	if name == "" {
		writeProblem(w, http.StatusNotFound, "not found", "no MCP server named")
		return
	}
	root := workspaceRoot(r)
	entry, ok := mcp.Resolve(root).Config.Lookup(name)
	if !ok {
		writeProblem(w, http.StatusNotFound, "not found", "no MCP server "+name)
		return
	}
	sourceParam := strings.TrimSpace(r.URL.Query().Get("source"))
	if sourceParam != "" && sourceParam != entry.Source {
		writeProblem(w, http.StatusConflict, "source mismatch", fmt.Sprintf("server %q is defined in %s", name, entry.Source))
		return
	}
	if entry.Source != mcp.SourceCreateCode && entry.Source != mcp.SourceCreateCodeGen {
		writeProblem(w, http.StatusConflict, "defined elsewhere", fmt.Sprintf("server %q is defined in %s; remove it there", name, entry.Source))
		return
	}

	// Saved values belong to the user's own definition; a project file that
	// names the same server and keys must not be able to delete them.
	var refs []string
	if entry.Source == mcp.SourceCreateCodeGen {
		for _, key := range entry.Config.SecretEnv {
			refs = append(refs, mcp.SecretRef(name, "env", key))
		}
		for _, key := range entry.Config.SecretHeaders {
			refs = append(refs, mcp.SecretRef(name, "header", key))
		}
	}
	stopMCPSignIn(name)
	scope := mcp.ScopeProject
	if entry.Source == mcp.SourceCreateCodeGen {
		scope = mcp.ScopeUser
	}
	if _, err := mcp.RemoveServer(root, name, scope); err != nil {
		writeProblem(w, http.StatusInternalServerError, "server not removed", "the MCP server could not be removed")
		return
	}
	var firstErr error
	noteErr := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	noteErr(mcp.ForgetTrust(root, entry.Source, name))
	noteErr(mcp.DeleteTokens(name))
	noteErr(mcp.ClearPendingAuth(name))
	noteErr(mcp.DeleteClientRegistration(name))
	for _, ref := range refs {
		if _, err := config.RemoveSecretKeys(ref, 0); err != nil {
			noteErr(err)
		}
	}
	tool.RefreshMCPTools()
	if firstErr != nil {
		writeProblem(w, http.StatusInternalServerError, "cleanup incomplete", "the MCP server definition was removed but cleanup did not finish")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "removed": true})
}

type mcpCheckTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
}

type mcpCheckResponse struct {
	OK          bool           `json:"ok"`
	NeedsSignIn bool           `json:"needsSignIn"`
	Message     string         `json:"message"`
	Tools       []mcpCheckTool `json:"tools"`
}

func (s *server) handleMCPCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	var input struct {
		Name string `json:"name"`
	}
	if !decodeSingleJSONObject(w, r, 16<<10, "invalid MCP check", "provide a server name", &input) {
		return
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		writeProblem(w, http.StatusBadRequest, "missing name", "name the MCP server")
		return
	}
	entry, ok := mcp.Resolve(workspaceRoot(r)).Config.Lookup(name)
	if !ok {
		writeProblem(w, http.StatusNotFound, "not found", "no MCP server "+name)
		return
	}
	if !entry.Enabled || !entry.Trusted {
		writeProblem(w, http.StatusConflict, "server unavailable", "the MCP server must be enabled and trusted before checking")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), mcpCheckTimeout)
	defer cancel()
	writeJSON(w, http.StatusOK, runMCPCheck(ctx, entry))
}

func runMCPCheck(ctx context.Context, entry mcp.Entry) mcpCheckResponse {
	tools := []mcpCheckTool{}
	fail := func(err error, message string) mcpCheckResponse {
		needsSignIn := mcpNeedsSignIn(err)
		if message == "" {
			if needsSignIn {
				message = "sign-in required"
			} else {
				message = err.Error()
			}
		}
		return mcpCheckResponse{
			OK:          false,
			NeedsSignIn: needsSignIn,
			Message:     sanitizeMCPMessage(message, entry),
			Tools:       tools,
		}
	}
	if entry.Transport() == "stdio" && entry.Config.Command != "" {
		if _, err := exec.LookPath(entry.Config.Command); err != nil {
			return fail(err, "command not found: "+entry.Config.Command)
		}
	}
	sess, err := mcp.Start(ctx, entry.Config)
	if err != nil {
		if entry.Transport() == "stdio" && missingCommandError(err) {
			return fail(err, "command not found: "+entry.Config.Command)
		}
		return fail(err, "")
	}
	defer sess.Close()
	if err := sess.Initialize(); err != nil {
		return fail(err, "")
	}
	listed, err := sess.ListTools()
	if err != nil {
		return fail(err, "")
	}
	for _, t := range listed {
		tools = append(tools, mcpCheckTool{
			Name:        t.Name,
			Description: truncateRunes(t.Description, maxMCPCheckDescription),
			Enabled:     !entry.Config.ToolDisabled(t.Name),
		})
	}
	return mcpCheckResponse{
		OK:          true,
		NeedsSignIn: false,
		Message:     "connected",
		Tools:       tools,
	}
}

func missingCommandError(err error) bool {
	if errors.Is(err, exec.ErrNotFound) {
		return true
	}
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "executable file not found") || strings.Contains(msg, "system cannot find the file")
}

func mcpNeedsSignIn(err error) bool {
	if err == nil {
		return false
	}
	var authErr *mcp.ErrOAuthRequired
	if errors.As(err, &authErr) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "http 401") || strings.Contains(msg, "401 unauthorized")
}

func sanitizeMCPMessage(message string, entry mcp.Entry) string {
	values := map[string]bool{}
	add := func(value string) {
		if strings.TrimSpace(value) == "" {
			return
		}
		values[value] = true
		for _, part := range strings.Fields(value) {
			if part != "" {
				values[part] = true
			}
		}
	}
	for _, value := range entry.Config.Env {
		add(value)
	}
	for _, value := range entry.Config.Headers {
		add(value)
	}
	list := make([]string, 0, len(values))
	for value := range values {
		list = append(list, value)
	}
	sort.Slice(list, func(i, j int) bool {
		if len(list[i]) != len(list[j]) {
			return len(list[i]) > len(list[j])
		}
		return list[i] < list[j]
	})
	redacted := message
	for _, value := range list {
		redacted = strings.ReplaceAll(redacted, value, "[redacted]")
	}
	return truncateRunes(strings.TrimSpace(redacted), 500)
}

func normalizeDisabledTools(in []string) ([]string, error) {
	if len(in) > maxMCPDisabledTools {
		return nil, fmt.Errorf("at most %d disabled tools are allowed", maxMCPDisabledTools)
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, name := range in {
		if containsControlString(name) {
			return nil, errors.New("disabled tool names must not contain control characters")
		}
		if n := utf8.RuneCountInString(name); n < 1 || n > maxMCPDisabledToolsName {
			return nil, fmt.Errorf("each disabled tool name must be 1 to %d characters", maxMCPDisabledToolsName)
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out, nil
}
