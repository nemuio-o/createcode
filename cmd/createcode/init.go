package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/model"
	"github.com/nemuio-o/createcode/internal/provider"
)

const onboardingSchemaVersion = 1

// onboardVerifyTimeout is a variable so tests can shorten the live check.
var onboardVerifyTimeout = 10 * time.Second

// onboardingState is the completion record at ~/.createcode/onboarding.json.
// It never contains credential values.
type onboardingState struct {
	SchemaVersion int    `json:"schema_version"`
	CompletedAt   string `json:"completed_at"`
	Provider      string `json:"provider,omitempty"`
	Model         string `json:"model,omitempty"`
	APIKeyEnv     string `json:"api_key_env,omitempty"`
	Verified      bool   `json:"verified"`
}

type initEnvCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

type initReport struct {
	AlreadyComplete bool              `json:"already_complete,omitempty"`
	Scaffold        []string          `json:"scaffold,omitempty"`
	Environment     []initEnvCheck    `json:"environment,omitempty"`
	Settings        map[string]string `json:"settings,omitempty"`
	Next            []string          `json:"next,omitempty"`
	Verified        bool              `json:"verified"`
	StatePath       string            `json:"state_path,omitempty"`
}

type initOptions struct {
	cwd         string
	provider    string
	apiKeyEnv   string
	model       string
	yes         bool
	force       bool
	verify      bool
	json        bool
	providerSet bool
	apiKeySet   bool
	modelSet    bool
}

// initCmd runs the first-run setup: environment checks, provider/credential
// selection, a default model, an optional live check, and a completion record.
func initCmd(args []string) error {
	opts, err := parseInitArgs(args)
	if err != nil {
		return err
	}
	statePath := onboardingStatePath()
	state, err := loadOnboardingState(statePath)
	if err != nil {
		return err
	}
	if state != nil && !opts.force {
		return printAlreadyOnboarded(state, opts.json)
	}

	userPath := config.UserConfigPath()
	userValues := readConfigValues(userPath)
	projectValues := readConfigValues(config.ProjectConfigPath(opts.cwd))
	merged := mergeConfigValues(userValues, projectValues)

	if !opts.providerSet {
		opts.provider = firstNonEmptyValue(merged["provider"], "commandcode")
	}
	if !opts.apiKeySet {
		if v := strings.TrimSpace(merged["api_key_env"]); v != "" {
			opts.apiKeyEnv = v
		} else {
			opts.apiKeyEnv = defaultAPIKeyEnv(opts.provider)
		}
	}
	if !opts.modelSet {
		if v := strings.TrimSpace(merged["model"]); v != "" {
			opts.model = v
		} else {
			opts.model = config.DefaultModel
		}
	}
	if strings.TrimSpace(opts.provider) == "" {
		return fmt.Errorf("--provider requires a value")
	}
	if strings.TrimSpace(opts.apiKeyEnv) == "" {
		return fmt.Errorf("--api-key-env requires a value")
	}
	if !validEnvName(opts.apiKeyEnv) {
		return fmt.Errorf("invalid --api-key-env %q", opts.apiKeyEnv)
	}
	if !config.KeyEnvAllowed(opts.apiKeyEnv) {
		return fmt.Errorf("api_key_env %q is not an allowlisted provider variable; pass --allow-env %s to allow it", opts.apiKeyEnv, opts.apiKeyEnv)
	}
	if strings.TrimSpace(opts.model) == "" {
		return fmt.Errorf("--model requires a value")
	}

	if !opts.yes && stdinIsTerminal() {
		opts.provider, opts.apiKeyEnv, opts.model = promptInitValues(opts)
	}

	opts.model = resolveModelID(opts.model)
	report := initReport{
		Environment: checkInitEnvironment(opts.cwd),
		Next:        nextSteps(),
		StatePath:   statePath,
	}

	created, err := ensureScaffold(opts.cwd)
	if err != nil {
		return err
	}
	report.Scaffold = created

	effective, err := applyInitSettings(opts, merged)
	if err != nil {
		return err
	}
	opts.provider = effective["provider"]
	opts.apiKeyEnv = effective["api_key_env"]
	opts.model = effective["model"]
	report.Settings = effective

	keyStatus, err := applyInitSecret(opts)
	if err != nil {
		return err
	}

	if opts.verify {
		cfg := config.ResolveFor(opts.cwd)
		if strings.TrimSpace(cfg.APIKey) == "" {
			return fmt.Errorf("cannot verify: no API key available (set %s or use `createcode auth set`)", opts.apiKeyEnv)
		}
		ctx, cancel := context.WithTimeout(context.Background(), onboardVerifyTimeout)
		err := provider.NewWithKeys(cfg.BaseURL, configKeyPool(cfg)).Ping(ctx)
		cancel()
		if err != nil {
			if ctx.Err() == context.DeadlineExceeded {
				return fmt.Errorf("verify timed out after %s: %w", onboardVerifyTimeout, err)
			}
			return fmt.Errorf("verify failed: %w", err)
		}
		report.Verified = true
	}

	state = &onboardingState{
		SchemaVersion: onboardingSchemaVersion,
		CompletedAt:   time.Now().UTC().Format(time.RFC3339),
		Provider:      opts.provider,
		Model:         opts.model,
		APIKeyEnv:     opts.apiKeyEnv,
		Verified:      report.Verified,
	}
	if err := writeOnboardingState(statePath, state); err != nil {
		return err
	}

	if opts.json {
		return printJSON(report)
	}
	printInitReport(report, opts, keyStatus)
	return nil
}

func parseInitArgs(args []string) (initOptions, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return initOptions{}, err
	}
	opts := initOptions{cwd: cwd}
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--cwd":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("--cwd requires a value")
			}
			i++
			opts.cwd = args[i]
		case strings.HasPrefix(args[i], "--cwd="):
			opts.cwd = strings.TrimPrefix(args[i], "--cwd=")
		case args[i] == "--provider":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("--provider requires a value")
			}
			i++
			opts.provider = args[i]
			opts.providerSet = true
		case strings.HasPrefix(args[i], "--provider="):
			opts.provider = strings.TrimPrefix(args[i], "--provider=")
			opts.providerSet = true
		case args[i] == "--api-key-env":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("--api-key-env requires a value")
			}
			i++
			opts.apiKeyEnv = args[i]
			opts.apiKeySet = true
		case strings.HasPrefix(args[i], "--api-key-env="):
			opts.apiKeyEnv = strings.TrimPrefix(args[i], "--api-key-env=")
			opts.apiKeySet = true
		case args[i] == "--model":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("--model requires a value")
			}
			i++
			opts.model = args[i]
			opts.modelSet = true
		case strings.HasPrefix(args[i], "--model="):
			opts.model = strings.TrimPrefix(args[i], "--model=")
			opts.modelSet = true
		case args[i] == "--allow-env":
			if i+1 >= len(args) {
				return opts, fmt.Errorf("--allow-env requires a value")
			}
			i++
			addAllowedEnv(args[i])
		case strings.HasPrefix(args[i], "--allow-env="):
			addAllowedEnv(strings.TrimPrefix(args[i], "--allow-env="))
		case args[i] == "--yes" || args[i] == "-y":
			opts.yes = true
		case args[i] == "--force":
			opts.force = true
		case args[i] == "--verify":
			opts.verify = true
		case args[i] == "--json":
			opts.json = true
		default:
			return opts, fmt.Errorf("usage: createcode init [--cwd DIR] [--provider NAME] [--api-key-env ENV] [--allow-env ENV] [--model NAME] [--yes] [--force] [--verify] [--json]")
		}
	}
	if strings.TrimSpace(opts.cwd) == "" {
		return opts, fmt.Errorf("--cwd requires a value")
	}
	return opts, nil
}

// addAllowedEnv extends CREATECODE_ALLOW_ENV for this process so init can accept
// a provider variable that is not in the built-in allowlist.
func addAllowedEnv(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	current := strings.TrimSpace(os.Getenv("CREATECODE_ALLOW_ENV"))
	if current == "" {
		_ = os.Setenv("CREATECODE_ALLOW_ENV", name)
		return
	}
	_ = os.Setenv("CREATECODE_ALLOW_ENV", current+","+name)
}

// applyInitSettings writes provider/model settings without clobbering existing
// values unless --force is set. projectValues are considered read-only, so when
// a project-level value exists it is reported and retained.
func applyInitSettings(opts initOptions, merged map[string]string) (map[string]string, error) {
	effective := map[string]string{}
	write := func(key, value string) error {
		if strings.TrimSpace(value) == "" {
			return nil
		}
		existingAny := strings.TrimSpace(merged[key])
		effective[key] = value
		if existingAny != "" && !opts.force {
			effective[key] = existingAny
			if existingAny != value {
				fmt.Fprintf(os.Stderr, "note: keeping existing %s = %s (proposed: %s; use --force to replace)\n", key, existingAny, value)
			}
			return nil
		}
		return config.SetUserConfig(key, value)
	}
	if err := write("provider", opts.provider); err != nil {
		return nil, err
	}
	if err := write("api_key_env", opts.apiKeyEnv); err != nil {
		return nil, err
	}
	if err := write("model", opts.model); err != nil {
		return nil, err
	}
	return effective, nil
}

// applyInitSecret stores the credential value read from the named environment
// variable through the existing auth store. A value is never accepted as an
// init argument, and an existing credential is preserved without --force.
func applyInitSecret(opts initOptions) (string, error) {
	existing, err := config.GetSecret(config.DefaultSecretName)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(existing) != "" && !opts.force {
		return "kept existing credential", nil
	}
	value := strings.TrimSpace(os.Getenv(opts.apiKeyEnv))
	if value == "" {
		return fmt.Sprintf("missing (set %s)", opts.apiKeyEnv), nil
	}
	if err := config.SetSecret(config.DefaultSecretName, value); err != nil {
		return "", err
	}
	return "stored from " + opts.apiKeyEnv, nil
}

func printInitReport(report initReport, opts initOptions, keyStatus string) {
	fmt.Println("createcode init")
	fmt.Println("  workspace:", opts.cwd)
	if len(report.Scaffold) == 0 {
		fmt.Println("  .createcode: present")
	} else {
		fmt.Printf("  .createcode: created %d file(s)\n", len(report.Scaffold))
	}
	fmt.Println("  environment:")
	for _, c := range report.Environment {
		line := "    " + c.Name + ": " + c.Status
		if c.Detail != "" {
			line += " (" + c.Detail + ")"
		}
		fmt.Println(line)
	}
	fmt.Println("  provider:", opts.provider)
	fmt.Println("  api key env:", opts.apiKeyEnv)
	fmt.Println("  api key:", keyStatus)
	fmt.Println("  model:", opts.model)
	if opts.verify {
		fmt.Println("  verify: ok")
	}
	fmt.Println("next steps:")
	for _, step := range report.Next {
		fmt.Println("  -", step)
	}
}

func printAlreadyOnboarded(state *onboardingState, jsonOut bool) error {
	if jsonOut {
		return printJSON(initReport{
			AlreadyComplete: true,
			Verified:        state.Verified,
			Next:            nextSteps(),
			StatePath:       onboardingStatePath(),
		})
	}
	fmt.Printf("createcode is already set up (completed %s).\n", state.CompletedAt)
	if state.Provider != "" {
		fmt.Println("provider:", state.Provider, " model:", state.Model)
	}
	fmt.Println("re-run with --force to change settings.")
	fmt.Println("next steps:")
	for _, step := range nextSteps() {
		fmt.Println("  -", step)
	}
	return nil
}

func nextSteps() []string {
	return []string{
		`run:    createcode run "<task>"`,
		"serve:  createcode serve",
		"doctor: createcode doctor",
	}
}

func checkInitEnvironment(cwd string) []initEnvCheck {
	checks := []initEnvCheck{
		toolCheck("go", "go"),
		toolCheck("node", "node"),
		toolCheck("git", "git"),
	}
	status, detail := writableDir(cwd)
	checks = append(checks, initEnvCheck{Name: "workspace", Status: status, Detail: detail})
	if path := config.UserConfigPath(); path != "" {
		if _, err := os.Stat(path); err == nil {
			checks = append(checks, initEnvCheck{Name: "user config", Status: "present", Detail: path})
		} else {
			checks = append(checks, initEnvCheck{Name: "user config", Status: "absent"})
		}
	}
	if path := config.ProjectConfigPath(cwd); path != "" {
		if _, err := os.Stat(path); err == nil {
			checks = append(checks, initEnvCheck{Name: "project config", Status: "present", Detail: path})
		} else {
			checks = append(checks, initEnvCheck{Name: "project config", Status: "absent"})
		}
	}
	if names, err := config.SecretNames(); err == nil && len(names) > 0 {
		checks = append(checks, initEnvCheck{Name: "credentials", Status: "present"})
	} else {
		checks = append(checks, initEnvCheck{Name: "credentials", Status: "absent"})
	}
	if _, err := os.Stat(onboardingStatePath()); err == nil {
		checks = append(checks, initEnvCheck{Name: "onboarding", Status: "present"})
	} else {
		checks = append(checks, initEnvCheck{Name: "onboarding", Status: "absent"})
	}
	return checks
}

func toolCheck(label, binary string) initEnvCheck {
	if path, err := exec.LookPath(binary); err == nil {
		return initEnvCheck{Name: label, Status: "ok", Detail: path}
	}
	return initEnvCheck{Name: label, Status: "missing"}
}

func writableDir(dir string) (string, string) {
	f, err := os.CreateTemp(dir, ".createcode-init-*")
	if err != nil {
		return "not writable", err.Error()
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return "writable", ""
}

func defaultAPIKeyEnv(providerName string) string {
	switch strings.ToLower(strings.TrimSpace(providerName)) {
	case "anthropic", "claude":
		return "ANTHROPIC_API_KEY"
	case "gemini", "google":
		return "GEMINI_API_KEY"
	case "openai":
		return "OPENAI_API_KEY"
	default:
		return "CREATECODE_API_KEY"
	}
}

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

func stdinIsTerminal() bool {
	info, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func promptInitValues(opts initOptions) (string, string, string) {
	reader := bufio.NewReader(os.Stdin)
	providerName := promptLine(reader, "provider", opts.provider)
	apiKeyEnv := promptLine(reader, "api key env", defaultAPIKeyEnv(providerName))
	modelName := promptInitModel(reader, opts.model)
	return providerName, apiKeyEnv, modelName
}

func promptLine(reader *bufio.Reader, label, def string) string {
	fmt.Printf("%s [%s]: ", label, def)
	line, err := reader.ReadString('\n')
	if err != nil && line == "" {
		return def
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return def
	}
	return line
}

func promptInitModel(reader *bufio.Reader, def string) string {
	entries := sortedModelNames()
	if len(entries) == 0 {
		return def
	}
	fmt.Println("models:")
	for i, m := range entries {
		mark := " "
		if m.ID == def {
			mark = "*"
		}
		fmt.Printf("  %s%2d. %-10s %s (%s)\n", mark, i+1, m.Group, m.ID, m.Name)
	}
	for {
		fmt.Printf("model number or ID [%s]: ", def)
		line, err := reader.ReadString('\n')
		if err != nil && line == "" {
			return def
		}
		line = strings.TrimSpace(line)
		if line == "" {
			return def
		}
		if n, err := parsePositiveInt(line); err == nil && n >= 1 && n <= len(entries) {
			return entries[n-1].ID
		}
		if m, ok := model.Resolve(line); ok {
			return m.ID
		}
		return line
	}
}

func sortedModelNames() []model.Model {
	entries := model.All()
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Group != entries[j].Group {
			return entries[i].Group < entries[j].Group
		}
		return entries[i].Name < entries[j].Name
	})
	return entries
}

func parsePositiveInt(s string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 1 {
		return 0, fmt.Errorf("invalid number %q", s)
	}
	return n, nil
}

func onboardingStatePath() string {
	if p := strings.TrimSpace(os.Getenv("CREATECODE_ONBOARDING")); p != "" {
		return p
	}
	cfg := config.UserConfigPath()
	if cfg == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(cfg), "onboarding.json")
}

func loadOnboardingState(path string) (*onboardingState, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var state onboardingState
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("onboarding state is not valid JSON: %w", err)
	}
	if state.SchemaVersion != onboardingSchemaVersion {
		return nil, fmt.Errorf("unsupported onboarding state version %d", state.SchemaVersion)
	}
	if strings.TrimSpace(state.CompletedAt) == "" {
		return nil, nil
	}
	return &state, nil
}

func writeOnboardingState(path string, state *onboardingState) error {
	if path == "" {
		return fmt.Errorf("cannot locate the onboarding state path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(path), ".onboarding-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// readConfigValues reads simple key = value lines from one config file.
func readConfigValues(path string) map[string]string {
	out := map[string]string{}
	if path == "" {
		return out
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	data = []byte(strings.TrimPrefix(string(data), "\ufeff"))
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		out[strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	return out
}

func mergeConfigValues(base, override map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range override {
		out[k] = v
	}
	return out
}

func firstNonEmptyValue(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
