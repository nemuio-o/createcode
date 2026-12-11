package config

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

const (
	DefaultBaseURL = "https://api.commandcode.ai/provider/v1"
	DefaultModel   = "deepseek/deepseek-v4.1-flash"
)

var (
	// ErrUserSettingsConflict means the user config file changed since it was
	// read by the caller. The caller must reload before attempting another save.
	ErrUserSettingsConflict = errors.New("user settings changed")
	userSettingsWriteMu     sync.Mutex
	editableUserSettings    = map[string]bool{
		"model":                 true,
		"base_url":              true,
		"budget.tokens":         true,
		"budget.steps":          true,
		"serve.max_concurrency": true,
		// Behaviour switches exposed by /api/v1/settings (see settings.go).
		"desktop.control":      true,
		"desktop.allowed_apps": true,
		"keep_awake":           true,
		"editor.command":       true,
		"handover.files":       true,
		"folder_modes":         true,
		"searxng.url":          true,
	}
)

// Config holds the minimal provider settings for the agent.
type Config struct {
	BaseURL string
	APIKey  string
	// APIKeys is the ordered credential pool for the active provider. The first
	// key is APIKey; environment keys come first, followed by stored keys.
	APIKeys []string
	// KeyProvider is the credential-store name selected for this configuration.
	KeyProvider string
	Model       string
	// MaxConcurrency is the serve concurrency limit (0 = caller default).
	MaxConcurrency int
	// BudgetTokens is the per-run token usage stop threshold (0 = unlimited).
	// A provider response admitted below the threshold may still take the run over it.
	BudgetTokens int
	// BudgetSteps caps executed tool calls and agent turns (0 = agent default).
	BudgetSteps int
	// DevCommand is a custom dev-server command (overrides detection).
	DevCommand string
	// DevPort is a custom dev-server port (overrides the detected port; 0 = use detected).
	DevPort int
	// Profile is the resolved config profile name ("" when none selected).
	Profile string
	// ServeAuth requests authentication on the local HTTP API.
	ServeAuth bool
	// ServeToken is the bearer token required when auth is enabled. It is read
	// from the environment only (CREATECODE_SERVE_TOKEN), never a file.
	ServeToken string
	// Warnings lists security-relevant settings that were ignored while
	// resolving the configuration (for example an api_key_env that is not an
	// allowlisted provider variable). Callers should show them to the user.
	Warnings []string
}

// AuthEnabled reports whether the local API should require a token.
func (c Config) AuthEnabled() bool { return c.ServeAuth || c.ServeToken != "" }

// TokenMatches reports whether got equals the configured serve token, using a
// constant-time comparison. It is false when no token is configured.
func (c Config) TokenMatches(got string) bool {
	if c.ServeToken == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c.ServeToken), []byte(got)) == 1
}

// ResolveProfileFor reads configuration (env, then the user-level config file,
// then <dir>/.createcode/config) with the named profile applied on top of the
// top-level keys. An empty profile picks the CREATECODE_PROFILE env var, then
// the merged file's `profile` key. An empty dir uses the current directory.
// Precedence (later wins): default < user config < project config <
// profile.<name>.<key> < environment variable.
func ResolveProfileFor(dir, profile string) Config {
	file := readConfigFile(dir)
	if profile == "" {
		profile = firstNonEmpty(os.Getenv("CREATECODE_PROFILE"), file["profile"])
	}
	baseURL := firstNonEmpty(os.Getenv("CREATECODE_BASE_URL"), profKey(file, profile, "base_url"), file["base_url"], DefaultBaseURL)
	// A base URL that comes from a project config is repository-controlled: only
	// send credentials to known provider hosts (or loopback) in that case. Env and
	// user-level settings are operator-controlled and trusted as-is.
	projectBase := firstNonEmpty(profKey(readConfigFileAt(ProjectConfigPath(dir)), profile, "base_url"), readConfigFileAt(ProjectConfigPath(dir))["base_url"])
	baseURLFromProject := projectBase != "" && projectBase == baseURL
	trustBase := !baseURLFromProject || trustedBaseURL(baseURL, false)
	model := firstNonEmpty(os.Getenv("CREATECODE_MODEL"), profKey(file, profile, "model"), file["model"], DefaultModel)
	apiKeyEnv := firstNonEmpty(profKey(file, profile, "api_key_env"), file["api_key_env"])
	concurrency := os.Getenv("CREATECODE_SERVE_MAX_CONCURRENCY")
	if concurrency == "" {
		concurrency = profKey(file, profile, "serve.max_concurrency")
	}
	if concurrency == "" {
		concurrency = file["serve.max_concurrency"]
	}
	tokens := strings.TrimSpace(os.Getenv("CREATECODE_BUDGET"))
	if tokens == "" {
		tokens = profKey(file, profile, "budget.tokens")
	}
	if tokens == "" {
		tokens = file["budget.tokens"]
	}
	steps := strings.TrimSpace(os.Getenv("CREATECODE_STEPS"))
	if steps == "" {
		steps = profKey(file, profile, "budget.steps")
	}
	if steps == "" {
		steps = file["budget.steps"]
	}
	serveAuth := os.Getenv("CREATECODE_SERVE_AUTH")
	if serveAuth == "" {
		serveAuth = profKey(file, profile, "serve.auth")
	}
	if serveAuth == "" {
		serveAuth = file["serve.auth"]
	}
	devCommand := firstNonEmpty(os.Getenv("CREATECODE_DEV_COMMAND"), profKey(file, profile, "dev.command"), file["dev.command"])
	devPort := strings.TrimSpace(os.Getenv("CREATECODE_DEV_PORT"))
	if devPort == "" {
		devPort = profKey(file, profile, "dev.port")
	}
	if devPort == "" {
		devPort = file["dev.port"]
	}
	apiKey, apiKeys, keyProvider, keyWarnings := resolveAPIKey(trustBase, baseURL, apiKeyEnv)
	return Config{
		BaseURL:        baseURL,
		APIKey:         apiKey,
		APIKeys:        apiKeys,
		KeyProvider:    keyProvider,
		Model:          model,
		MaxConcurrency: positiveInt(concurrency),
		BudgetTokens:   positiveInt(tokens),
		BudgetSteps:    positiveInt(steps),
		DevCommand:     strings.TrimSpace(devCommand),
		DevPort:        portInt(devPort),
		Profile:        profile,
		ServeAuth:      truthy(serveAuth),
		ServeToken:     strings.TrimSpace(os.Getenv("CREATECODE_SERVE_TOKEN")),
		Warnings:       keyWarnings,
	}
}

// envSecret reads a configured API-key environment variable. Invalid names are
// ignored so a bad config value cannot reach os.Getenv.
func envSecret(name string) string {
	name = strings.TrimSpace(name)
	if !validEnvName(name) {
		return ""
	}
	return strings.TrimSpace(os.Getenv(name))
}

// trustedKeyHosts lists provider hosts that may receive credentials. Requests to
// any other host are refused unless the operator opts in with
// CREATECODE_TRUSTED_HOSTS, so a project config committed to a repository cannot
// exfiltrate secrets to an arbitrary endpoint.
var trustedKeyHosts = map[string]bool{
	"api.commandcode.ai":                true,
	"api.deepseek.com":                  true,
	"api.openai.com":                    true,
	"api.anthropic.com":                 true,
	"generativelanguage.googleapis.com": true,
}

// keyEnvPrefixes are the provider prefixes accepted from the api_key_env
// setting. Names outside this set must be allowlisted with CREATECODE_ALLOW_ENV.
var keyEnvPrefixes = []string{"COMMANDCODE", "DEEPSEEK", "OPENAI", "ANTHROPIC", "GEMINI", "GOOGLE", "TAVILY", "SERPER", "BRAVE", "EXA", "CREATECODE"}

func splitEnvList(v string) []string {
	var out []string
	for _, part := range strings.Split(v, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// trustedBaseURL reports whether a base URL may receive an API key. Loopback is
// always allowed (local gateways); other hosts must be a known provider or be
// listed in CREATECODE_TRUSTED_HOSTS.
func trustedBaseURL(raw string, allowLoopback bool) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if allowLoopback && (host == "localhost" || host == "127.0.0.1" || host == "::1") {
		return true
	}
	if trustedKeyHosts[host] {
		return true
	}
	for _, allowed := range splitEnvList(os.Getenv("CREATECODE_TRUSTED_HOSTS")) {
		if strings.EqualFold(strings.TrimSpace(allowed), host) {
			return true
		}
	}
	return false
}

// KeyEnvAllowed reports whether api_key_env may name this variable. Only
// provider-shaped names are accepted unless CREATECODE_ALLOW_ENV lists it.
func KeyEnvAllowed(name string) bool {
	n := strings.ToUpper(strings.TrimSpace(name))
	if n == "" || !validEnvName(n) {
		return false
	}
	for _, allowed := range splitEnvList(os.Getenv("CREATECODE_ALLOW_ENV")) {
		if strings.EqualFold(strings.TrimSpace(allowed), n) {
			return true
		}
	}
	if !strings.HasSuffix(n, "_API_KEY") && !strings.HasSuffix(n, "_KEY") && !strings.HasSuffix(n, "_TOKEN") {
		return false
	}
	for _, prefix := range keyEnvPrefixes {
		if n == prefix || strings.HasPrefix(n, prefix+"_") {
			// CREATECODE_* covers many unrelated settings (serve tokens, paths,
			// base URLs). Only the API key variable itself may supply credentials.
			if prefix == "CREATECODE" && !strings.HasSuffix(n, "_API_KEY") {
				return false
			}
			return true
		}
	}
	return false
}

// resolveAPIKey chooses an ordered key pool without ever forwarding environment
// secrets to an untrusted endpoint. Environment keys are the head of the pool;
// stored keys for the selected provider follow.
func resolveAPIKey(trustBase bool, baseURL, envName string) (string, []string, string, []string) {
	if !trustBase {
		return "", nil, DefaultSecretName, []string{fmt.Sprintf("refusing to send credentials to untrusted base_url %q (add the host to CREATECODE_TRUSTED_HOSTS to allow it)", baseURL)}
	}
	var warnings []string
	envKeys := []string{
		strings.TrimSpace(os.Getenv("CREATECODE_API_KEY")),
		strings.TrimSpace(os.Getenv("COMMANDCODE_API_KEY")),
	}
	if envName != "" {
		switch {
		case !KeyEnvAllowed(envName):
			warnings = append(warnings, fmt.Sprintf("ignoring api_key_env %q: not an allowlisted provider variable (set CREATECODE_ALLOW_ENV to allow it)", envName))
		default:
			envKeys = append(envKeys, envSecret(envName))
		}
	}
	envKeys = append(envKeys, splitEnvList(os.Getenv("CREATECODE_API_KEYS"))...)
	envKeys = dedupeKeys(envKeys)

	provider := selectedKeyProvider(baseURL, envName)
	storedKeys, _ := KeyPool(provider)
	keys := dedupeKeys(append(envKeys, storedKeys...))
	apiKey := ""
	if len(keys) > 0 {
		apiKey = keys[0]
	}
	return apiKey, keys, provider, warnings
}

// selectedKeyProvider prefers a provider-shaped api_key_env and then the base
// URL host, but only when that provider actually has stored keys. The default
// provider keeps existing single-key stores usable.
func selectedKeyProvider(baseURL, envName string) string {
	candidates := make([]string, 0, 3)
	if envName != "" && KeyEnvAllowed(envName) {
		if provider := providerFromEnvName(envName); provider != "" {
			candidates = append(candidates, provider)
		}
	}
	if provider := providerFromBaseURL(baseURL); provider != "" {
		candidates = append(candidates, provider)
	}
	candidates = append(candidates, DefaultSecretName)
	seen := map[string]bool{}
	for _, provider := range candidates {
		if seen[provider] || !validProviderName(provider) {
			continue
		}
		seen[provider] = true
		if keys, err := KeyPool(provider); err == nil && len(keys) > 0 {
			return provider
		}
	}
	return DefaultSecretName
}

func providerFromEnvName(envName string) string {
	name := strings.ToUpper(strings.TrimSpace(envName))
	switch {
	case name == "CREATECODE_API_KEY", name == "COMMANDCODE_API_KEY":
		return DefaultSecretName
	}
	for _, suffix := range []string{"_API_KEY", "_KEY", "_TOKEN"} {
		if strings.HasSuffix(name, suffix) {
			name = strings.TrimSuffix(name, suffix)
			break
		}
	}
	return strings.ToLower(strings.Trim(name, "_"))
}

func providerFromBaseURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	switch strings.ToLower(u.Hostname()) {
	case "api.deepseek.com":
		return "deepseek"
	case "api.openai.com":
		return "openai"
	case "api.anthropic.com":
		return "anthropic"
	case "generativelanguage.googleapis.com":
		return "gemini"
	default:
		return DefaultSecretName
	}
}

func dedupeKeys(keys []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		key = strings.TrimSpace(key)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
	}
	return out
}

// truthy parses a boolean-ish setting (1/true/yes/on, case-insensitive).
func truthy(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// portInt parses a TCP port (1-65535) or returns 0 when empty/invalid.
func portInt(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 1 || n > 65535 {
		return 0
	}
	return n
}

// profKey returns file["profile.<name>.<key>"], or "" when no profile is active.
func profKey(file map[string]string, profile, key string) string {
	if profile == "" {
		return ""
	}
	return file["profile."+profile+"."+key]
}

// ResolveFor reads configuration (env, then <dir>/.createcode/config) without
// requiring an API key. An empty dir uses the current directory.
func ResolveFor(dir string) Config { return ResolveProfileFor(dir, "") }

// SettingSourceFor reports which layer supplies a resolved setting. It uses
// the same merge and profile selection rules as ResolveProfileFor, without
// returning the setting's value. envName may be empty for file-only settings.
func SettingSourceFor(dir, key, envName string) string {
	if envName != "" && strings.TrimSpace(os.Getenv(envName)) != "" {
		return "environment"
	}
	user := readConfigFileAt(UserConfigPath())
	project := readConfigFileAt(ProjectConfigPath(dir))
	merged := make(map[string]string, len(user)+len(project))
	for k, v := range user {
		merged[k] = v
	}
	for k, v := range project {
		merged[k] = v
	}
	profile := firstNonEmpty(os.Getenv("CREATECODE_PROFILE"), merged["profile"])
	if profile != "" {
		profileKey := "profile." + profile + "." + key
		if strings.TrimSpace(project[profileKey]) != "" {
			return "project profile"
		}
		if strings.TrimSpace(user[profileKey]) != "" {
			return "user profile"
		}
	}
	if strings.TrimSpace(project[key]) != "" {
		return "project"
	}
	if strings.TrimSpace(user[key]) != "" {
		return "user"
	}
	return "default"
}

func positiveInt(s string) int {
	if s == "" {
		return 0
	}
	if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil && n > 0 {
		return n
	}
	return 0
}

// Resolve is ResolveFor for the current directory.
func Resolve() Config { return ResolveFor("") }

// Load is Resolve plus a required-API-key check.
func Load() (Config, error) { return requireKey(Resolve()) }

// LoadFor is ResolveFor plus a required-API-key check.
func LoadFor(dir string) (Config, error) { return requireKey(ResolveFor(dir)) }

// LoadProfileFor is ResolveProfileFor plus a required-API-key check.
func LoadProfileFor(dir, profile string) (Config, error) {
	return requireKey(ResolveProfileFor(dir, profile))
}

func requireKey(cfg Config) (Config, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return Config{}, errors.New("no API key: run `createcode provider setup` or set CREATECODE_API_KEY (or COMMANDCODE_API_KEY)")
	}
	return cfg, nil
}

// UserConfigPath returns the user-level config file path: the
// CREATECODE_USER_CONFIG override when set, otherwise ~/.createcode/config.
func UserConfigPath() string {
	if p := strings.TrimSpace(os.Getenv("CREATECODE_USER_CONFIG")); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".createcode", "config")
}

// ReadEditableUserSettings returns only the user-level settings that have a
// typed editor in the desktop application, together with an ETag for the
// entire user config file. The ETag intentionally changes for edits to other
// keys too, so a stale settings form cannot overwrite a concurrent config edit.
func ReadEditableUserSettings() (map[string]string, string, error) {
	path := UserConfigPath()
	if path == "" {
		return nil, "", errors.New("cannot locate user config directory")
	}
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, "", err
	}
	if os.IsNotExist(err) {
		data = nil
	}
	all := configValuesFrom(data)
	values := make(map[string]string, len(editableUserSettings))
	for key := range editableUserSettings {
		if value, ok := all[key]; ok {
			values[key] = value
		}
	}
	return values, userSettingsETag(data), nil
}

// UpdateEditableUserSettingsIfMatch atomically updates only the allowlisted
// top-level user settings. A nil value removes that key. A stable OS file lock
// serializes writers across server processes, while the ETag protects edits
// made by other tools between the read and write.
func UpdateEditableUserSettingsIfMatch(expectedETag string, changes map[string]*string) (string, error) {
	if len(changes) == 0 {
		return "", errors.New("no settings to update")
	}
	for key, value := range changes {
		if !editableUserSettings[key] || !validConfigKey(key) || isSecretConfigKey(key) {
			return "", fmt.Errorf("setting %q cannot be edited here", key)
		}
		if value != nil && strings.ContainsAny(*value, "\r\n") {
			return "", errors.New("setting values must not contain newlines")
		}
	}
	path := UserConfigPath()
	if path == "" {
		return "", errors.New("cannot locate user config directory")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	userSettingsWriteMu.Lock()
	defer userSettingsWriteMu.Unlock()
	unlock, err := lockUserConfigFile(path)
	if err != nil {
		return "", err
	}
	defer unlock()

	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("user config path must not be a symbolic link")
	} else if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	current, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if os.IsNotExist(err) {
		current = nil
	}
	if expectedETag == "" || expectedETag != userSettingsETag(current) {
		return "", ErrUserSettingsConflict
	}

	lines := configLinesFrom(current)
	keys := make([]string, 0, len(changes))
	for key := range changes {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	changed := make(map[string]bool, len(changes))
	for _, key := range keys {
		changed[key] = true
	}
	out := make([]string, 0, len(lines)+len(changes))
	written := make(map[string]bool, len(changes))
	for _, line := range lines {
		key, _, ok := cutConfigLine(line)
		if !ok || !changed[key] {
			out = append(out, line)
			continue
		}
		value := changes[key]
		if value == nil {
			continue
		}
		if !written[key] {
			out = append(out, key+" = "+strings.TrimSpace(*value))
			written[key] = true
		}
	}
	for _, key := range keys {
		if value := changes[key]; value != nil && !written[key] {
			out = append(out, key+" = "+strings.TrimSpace(*value))
		}
	}
	content := strings.Join(out, "\n")
	if content != "" {
		content += "\n"
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".createcode-config-*.tmp")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err = tmp.Chmod(0o600); err == nil {
		_, err = tmp.WriteString(content)
	}
	if err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return "", err
	}
	return userSettingsETag([]byte(content)), nil
}

func userSettingsETag(data []byte) string {
	sum := sha256.Sum256(data)
	return `"` + hex.EncodeToString(sum[:]) + `"`
}

// ProjectConfigPath returns <dir>/.createcode/config; an empty dir uses the
// current directory. Returns "" when no directory can be resolved.
func ProjectConfigPath(dir string) string {
	if dir == "" {
		wd, err := os.Getwd()
		if err != nil {
			return ""
		}
		dir = wd
	}
	return filepath.Join(dir, ".createcode", "config")
}

// childEnvBlocked reports whether a config-provided variable must not be handed
// to child processes. CREATECODE_* settings control trust, credentials, and
// configuration loading, so a repository config must not be able to override
// them for processes it spawns.
func childEnvBlocked(name string) bool {
	return strings.HasPrefix(strings.ToUpper(strings.TrimSpace(name)), "CREATECODE_")
}

// ResolveEnvFor returns the merged configuration's `env.<NAME>` variables with
// the `env.` prefix stripped. A `profile.<name>.env.<NAME>` key (top-level or
// profile-only) overrides the top-level value when that profile is active.
// Names that cannot be represented in a child environment are dropped.
//
// Restricted Mode: a repository the user has not trusted cannot inject child
// environment variables (PATH, GIT_CONFIG_*, NODE_OPTIONS, ...), because they
// would turn an approved harmless command into arbitrary code execution. Only
// the user-level config applies until the folder is trusted.
func ResolveEnvFor(dir, profile string) map[string]string {
	file := readConfigFileAt(UserConfigPath())
	if projectPath := ProjectConfigPath(dir); projectPath != "" {
		if project := readConfigFileAt(projectPath); len(project) > 0 && workspacetrust.IsTrusted(filepath.Dir(filepath.Dir(projectPath))) {
			for k, v := range project {
				file[k] = v
			}
		}
	}
	out := map[string]string{}
	for k, v := range file {
		if !strings.HasPrefix(k, "env.") {
			continue
		}
		if name := strings.TrimPrefix(k, "env."); validEnvName(name) && !childEnvBlocked(name) {
			out[name] = v
		}
	}
	if profile != "" {
		prefix := "profile." + profile + ".env."
		for k, v := range file {
			if !strings.HasPrefix(k, prefix) {
				continue
			}
			if name := strings.TrimPrefix(k, prefix); validEnvName(name) && !childEnvBlocked(name) {
				out[name] = v
			}
		}
	}
	return out
}

// validEnvName rejects names that cannot be set in a child process environment.
func validEnvName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		switch r {
		case '=', 0, ' ', '\t', '\n', '\r':
			return false
		}
	}
	return true
}

// ResolveEnv is ResolveEnvFor without a profile.
func ResolveEnv(dir string) map[string]string { return ResolveEnvFor(dir, "") }

// ExternalDirectories returns the configured external-directory allowlist from
// the user and project config (`permissions.external_directory`, plus the
// profile-scoped form). Repeated keys and list values are merged in file order;
// quotes are optional. An empty dir uses the current directory.
func ExternalDirectories(dir, profile string) []string {
	var out []string
	appendValues := func(path, key string) {
		if path == "" {
			return
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return
		}
		data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
		for _, line := range strings.Split(string(data), "\n") {
			k, v, ok := cutConfigLine(line)
			if !ok || k != key {
				continue
			}
			out = append(out, splitExternalList(v)...)
		}
	}
	keys := []string{"permissions.external_directory"}
	if profile != "" {
		keys = append(keys, "profile."+profile+".permissions.external_directory")
	}
	for _, key := range keys {
		appendValues(UserConfigPath(), key)
		appendValues(ProjectConfigPath(dir), key)
	}
	return out
}

// splitExternalList splits an external-directory value on commas, semicolons,
// or the platform path-list separator while preserving spaces inside paths.
func splitExternalList(value string) []string {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "[") && strings.HasSuffix(value, "]") {
		var arr []string
		if err := json.Unmarshal([]byte(value), &arr); err == nil {
			return arr
		}
		value = strings.TrimSuffix(strings.TrimPrefix(value, "["), "]")
	}
	var out []string
	sep := func(r rune) bool {
		return r == ',' || r == ';' || r == rune(os.PathListSeparator)
	}
	for _, p := range strings.FieldsFunc(value, sep) {
		p = strings.TrimSpace(p)
		if len(p) >= 2 && (p[0] == '"' && p[len(p)-1] == '"' || p[0] == '\'' && p[len(p)-1] == '\'') {
			p = p[1 : len(p)-1]
		}
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// SetUserConfig writes key = value into the user config file, creating it and
// its directory when needed. Comments and unrelated keys are preserved.
func SetUserConfig(key, value string) error { return updateUserConfig(key, value, false) }

// UnsetUserConfig removes key from the user config file (no-op when absent).
func UnsetUserConfig(key string) error { return updateUserConfig(key, "", true) }

func updateUserConfig(key, value string, remove bool) error {
	if !validConfigKey(key) {
		return fmt.Errorf("invalid config key %q", key)
	}
	if !remove && isSecretConfigKey(key) {
		return fmt.Errorf("refusing to store secret key %q in the config file; set it as an environment variable instead (e.g. CREATECODE_API_KEY)", key)
	}
	if strings.ContainsAny(value, "\r\n") {
		return errors.New("config value must not contain newlines")
	}
	path := UserConfigPath()
	if path == "" {
		return errors.New("cannot locate user config directory")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	lines, err := existingLines(path)
	if err != nil {
		return err
	}
	out := make([]string, 0, len(lines)+1)
	found := false
	replaced := false
	for _, line := range lines {
		if k, _, ok := cutConfigLine(line); ok && k == key {
			found = true
			if remove {
				continue // drop every matching line
			}
			if !replaced {
				out = append(out, key+" = "+value)
				replaced = true
			}
			continue // drop duplicate key lines after the first
		}
		out = append(out, line)
	}
	if remove && !found {
		return nil // nothing to remove: leave the file untouched
	}
	if !found && !remove {
		out = append(out, key+" = "+value)
	}
	content := strings.Join(out, "\n")
	if content != "" {
		content += "\n"
	}
	return os.WriteFile(path, []byte(content), 0o600)
}

func existingLines(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return configLinesFrom(data), nil
}

func configLinesFrom(data []byte) []string {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// readConfigFile merges the user-level config with the project-level config;
// project keys win on conflict.
// ProfileNames returns the profile names defined in the user/project config
// (keys of the form profile.<name>.<key>), sorted.
func ProfileNames(dir string) []string {
	seen := map[string]bool{}
	for k := range readConfigFile(dir) {
		rest, ok := strings.CutPrefix(k, "profile.")
		if !ok {
			continue
		}
		if i := strings.IndexByte(rest, '.'); i > 0 {
			seen[rest[:i]] = true
		}
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func readConfigFile(dir string) map[string]string {
	out := map[string]string{}
	for k, v := range readConfigFileAt(UserConfigPath()) {
		out[k] = v
	}
	for k, v := range readConfigFileAt(ProjectConfigPath(dir)) {
		out[k] = v
	}
	return out
}

func readConfigFileAt(path string) map[string]string {
	out := map[string]string{}
	if path == "" {
		return out
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for _, line := range configLinesFrom(data) { // tolerates a UTF-8 BOM
		if key, value, ok := cutConfigLine(line); ok {
			out[key] = value
		}
	}
	return out
}

func configValuesFrom(data []byte) map[string]string {
	out := map[string]string{}
	for _, line := range configLinesFrom(data) {
		if key, value, ok := cutConfigLine(line); ok {
			out[key] = value
		}
	}
	return out
}

// cutConfigLine parses a "key = value" line, ignoring blanks and comments.
func cutConfigLine(line string) (key, value string, ok bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return "", "", false
	}
	k, v, ok := strings.Cut(trimmed, "=")
	if !ok {
		return "", "", false
	}
	return strings.TrimSpace(k), strings.TrimSpace(v), true
}

// secretConfigKeys are key names that must never be persisted in the config
// file: credentials belong in the environment (CREATECODE_API_KEY etc.). Only
// the final dotted segment is matched, and env.* entries are exempt so
// project env vars can still be configured.
var secretConfigKeys = map[string]bool{
	"api_key":       true,
	"apikey":        true,
	"api-key":       true,
	"token":         true,
	"secret":        true,
	"password":      true,
	"passwd":        true,
	"access_key":    true,
	"client_secret": true,
}

func isSecretConfigKey(key string) bool {
	lower := strings.ToLower(key)
	if strings.HasPrefix(lower, "env.") {
		return false
	}
	seg := lower
	if i := strings.LastIndexByte(lower, '.'); i >= 0 {
		seg = lower[i+1:]
	}
	return secretConfigKeys[seg]
}

func validConfigKey(key string) bool {
	if key == "" {
		return false
	}
	for i, r := range key {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.' || r == '_' || r == '-':
			if i == 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
