package config

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

func TestLoadRequiresKey(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none.conf"))
	t.Setenv("CREATECODE_API_KEY", "")
	t.Setenv("COMMANDCODE_API_KEY", "")
	if _, err := Load(); err == nil {
		t.Fatal("expected an error when no key is set")
	}
}

func TestLoadDefaults(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none.conf"))
	t.Setenv("CREATECODE_API_KEY", "k")
	t.Setenv("CREATECODE_BASE_URL", "")
	t.Setenv("CREATECODE_MODEL", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BaseURL != DefaultBaseURL || cfg.Model != DefaultModel {
		t.Fatalf("cfg = %+v", cfg)
	}
}

func TestLoadFallsBackToCommandCodeKey(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none.conf"))
	t.Setenv("CREATECODE_API_KEY", "")
	t.Setenv("COMMANDCODE_API_KEY", "ck")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIKey != "ck" {
		t.Fatalf("key = %q", cfg.APIKey)
	}
}

func TestLoadFallsBackToConfiguredKeyEnv(t *testing.T) {
	userConfig := filepath.Join(t.TempDir(), "config")
	t.Setenv("CREATECODE_USER_CONFIG", userConfig)
	t.Setenv("CREATECODE_API_KEY", "")
	t.Setenv("COMMANDCODE_API_KEY", "")
	t.Setenv("DEEPSEEK_TEST_PROVIDER_API_KEY", "pk")
	if err := os.WriteFile(userConfig, []byte("api_key_env = DEEPSEEK_TEST_PROVIDER_API_KEY\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIKey != "pk" {
		t.Fatalf("key = %q, want pk", cfg.APIKey)
	}
}

func TestResolveWorksWithoutKey(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none.conf"))
	t.Setenv("CREATECODE_API_KEY", "")
	t.Setenv("COMMANDCODE_API_KEY", "")
	t.Setenv("CREATECODE_MODEL", "")
	cfg := Resolve()
	if cfg.Model != DefaultModel || cfg.BaseURL != DefaultBaseURL {
		t.Fatalf("resolve = %+v", cfg)
	}
}

func TestResolveProfileOverrides(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none.conf"))
	t.Setenv("CREATECODE_PROFILE", "")
	t.Setenv("CREATECODE_MODEL", "")
	t.Setenv("CREATECODE_BASE_URL", "")
	t.Setenv("CREATECODE_SERVE_MAX_CONCURRENCY", "")
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "config"), []byte("model = top\nprofile.work.model = work-model\nprofile.personal.model = personal-model\nprofile.work.serve.max_concurrency = 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// No profile selected: top-level key wins.
	cfg := ResolveProfileFor(dir, "")
	if cfg.Model != "top" {
		t.Fatalf("default profile model = %q", cfg.Model)
	}
	// Explicit profile overrides top-level.
	cfg = ResolveProfileFor(dir, "work")
	if cfg.Model != "work-model" || cfg.MaxConcurrency != 3 {
		t.Fatalf("work profile = %+v", cfg)
	}
	// File default `profile` key.
	os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "config"), []byte("profile = personal\nmodel = top\nprofile.personal.model = personal-model\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg = ResolveProfileFor(dir, "")
	if cfg.Profile != "personal" || cfg.Model != "personal-model" {
		t.Fatalf("file-default profile = %+v", cfg)
	}
}

func TestResolveProfilePrecedence(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none.conf"))
	t.Setenv("CREATECODE_PROFILE", "")
	t.Setenv("CREATECODE_MODEL", "")
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "config"), []byte("model = top\nprofile.work.model = work-model\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Env beats explicit profile.
	t.Setenv("CREATECODE_MODEL", "env-model")
	if cfg := ResolveProfileFor(dir, "work"); cfg.Model != "env-model" {
		t.Fatalf("env should win, got %q", cfg.Model)
	}
	t.Setenv("CREATECODE_MODEL", "")
	// CREATECODE_PROFILE env selects the file profile.
	t.Setenv("CREATECODE_PROFILE", "work")
	if cfg := ResolveProfileFor(dir, ""); cfg.Profile != "work" || cfg.Model != "work-model" {
		t.Fatalf("env profile = %+v", cfg)
	}
	// Explicit flag beats CREATECODE_PROFILE.
	t.Setenv("CREATECODE_PROFILE", "personal")
	if cfg := ResolveProfileFor(dir, "work"); cfg.Model != "work-model" {
		t.Fatalf("flag should beat env profile, got %+v", cfg)
	}
}

func TestSettingSourceForMatchesResolutionPrecedence(t *testing.T) {
	dir := t.TempDir()
	userConfig := filepath.Join(t.TempDir(), "config")
	t.Setenv("CREATECODE_USER_CONFIG", userConfig)
	t.Setenv("CREATECODE_PROFILE", "work")
	t.Setenv("CREATECODE_MODEL", "")
	if err := os.WriteFile(userConfig, []byte("model = user-model\nprofile.work.model = user-profile-model\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	projectConfig := ProjectConfigPath(dir)
	if err := os.MkdirAll(filepath.Dir(projectConfig), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(projectConfig, []byte("model = project-model\nprofile.work.model = project-profile-model\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := SettingSourceFor(dir, "model", "CREATECODE_MODEL"); got != "project profile" {
		t.Fatalf("source with project profile = %q, want project profile", got)
	}
	t.Setenv("CREATECODE_MODEL", "environment-model")
	if got := SettingSourceFor(dir, "model", "CREATECODE_MODEL"); got != "environment" {
		t.Fatalf("source with environment override = %q, want environment", got)
	}
	t.Setenv("CREATECODE_MODEL", "")
	if err := os.WriteFile(projectConfig, []byte("model = project-model\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := SettingSourceFor(dir, "model", "CREATECODE_MODEL"); got != "user profile" {
		t.Fatalf("source with user profile = %q, want user profile", got)
	}
	if err := os.WriteFile(userConfig, []byte("model = user-model\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := SettingSourceFor(dir, "model", "CREATECODE_MODEL"); got != "project" {
		t.Fatalf("source with project setting = %q, want project", got)
	}
	if err := os.Remove(projectConfig); err != nil {
		t.Fatal(err)
	}
	if got := SettingSourceFor(dir, "model", "CREATECODE_MODEL"); got != "user" {
		t.Fatalf("source with user setting = %q, want user", got)
	}
	if err := os.Remove(userConfig); err != nil {
		t.Fatal(err)
	}
	if got := SettingSourceFor(dir, "model", "CREATECODE_MODEL"); got != "default" {
		t.Fatalf("source without a configured value = %q, want default", got)
	}
}

func TestResolveProfileBaseURLAndConcurrencyPrecedence(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none.conf"))
	t.Setenv("CREATECODE_PROFILE", "")
	t.Setenv("CREATECODE_BASE_URL", "")
	t.Setenv("CREATECODE_SERVE_MAX_CONCURRENCY", "")
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755)
	content := "base_url = https://top/v1\nserve.max_concurrency = 1\nprofile.work.base_url = https://work/v1\nprofile.work.serve.max_concurrency = 5\n"
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "config"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	// Profile overrides top-level for both keys.
	cfg := ResolveProfileFor(dir, "work")
	if cfg.BaseURL != "https://work/v1" || cfg.MaxConcurrency != 5 {
		t.Fatalf("work profile = %+v", cfg)
	}
	// Env beats the profile for both keys.
	t.Setenv("CREATECODE_BASE_URL", "https://env/v1")
	t.Setenv("CREATECODE_SERVE_MAX_CONCURRENCY", "9")
	cfg = ResolveProfileFor(dir, "work")
	if cfg.BaseURL != "https://env/v1" || cfg.MaxConcurrency != 9 {
		t.Fatalf("env should win = %+v", cfg)
	}
}

func TestResolveToleratesBOM(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none.conf"))
	t.Setenv("CREATECODE_PROFILE", "")
	t.Setenv("CREATECODE_MODEL", "")
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755)
	content := append([]byte("\xef\xbb\xbf"), []byte("model = bom-model\n")...)
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "config"), content, 0o644); err != nil {
		t.Fatal(err)
	}
	if cfg := ResolveProfileFor(dir, ""); cfg.Model != "bom-model" {
		t.Fatalf("BOM should be tolerated, got %q", cfg.Model)
	}
}

func TestUserConfigMergesUnderProject(t *testing.T) {
	userConfig := filepath.Join(t.TempDir(), "config")
	t.Setenv("CREATECODE_USER_CONFIG", userConfig)
	t.Setenv("CREATECODE_MODEL", "")
	t.Setenv("CREATECODE_BASE_URL", "")
	if err := os.WriteFile(userConfig, []byte("model = user-model\nprofile.work.model = user-work-model\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// No project config: user config applies.
	if cfg := ResolveFor(""); cfg.Model != "user-model" {
		t.Fatalf("no project: model = %q, want user-model", cfg.Model)
	}
	// Project config overrides user's top-level key.
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "config"), []byte("model = proj-model\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if cfg := ResolveProfileFor(dir, ""); cfg.Model != "proj-model" {
		t.Fatalf("project should win, got %q", cfg.Model)
	}
	// An explicit profile uses profile.<name>.<key> from the merged file.
	if cfg := ResolveProfileFor(dir, "work"); cfg.Model != "user-work-model" {
		t.Fatalf("profile key should beat project top-level, got %q", cfg.Model)
	}
}

func TestUserConfigEnvWins(t *testing.T) {
	userConfig := filepath.Join(t.TempDir(), "config")
	t.Setenv("CREATECODE_USER_CONFIG", userConfig)
	t.Setenv("CREATECODE_MODEL", "env-model")
	if err := os.WriteFile(userConfig, []byte("model = user-model\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if cfg := ResolveFor(""); cfg.Model != "env-model" {
		t.Fatalf("env should win, got %q", cfg.Model)
	}
}

func TestSetUnsetUserConfig(t *testing.T) {
	userConfig := filepath.Join(t.TempDir(), "config")
	t.Setenv("CREATECODE_USER_CONFIG", userConfig)
	if err := SetUserConfig("model", "m1"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(userConfig)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "model = m1\n" {
		t.Fatalf("file = %q", data)
	}
	// Preserve other content; update the key in place.
	if err := os.WriteFile(userConfig, []byte("# keep\nmodel = old\nserve.max_concurrency = 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SetUserConfig("model", "m2"); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(userConfig)
	want := "# keep\nmodel = m2\nserve.max_concurrency = 2\n"
	if string(data) != want {
		t.Fatalf("after set = %q, want %q", data, want)
	}
	if cfg := ResolveFor(""); cfg.Model != "m2" || cfg.MaxConcurrency != 2 {
		t.Fatalf("resolved = %+v", cfg)
	}
	// Unset removes only the target key.
	if err := UnsetUserConfig("model"); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(userConfig)
	want = "# keep\nserve.max_concurrency = 2\n"
	if string(data) != want {
		t.Fatalf("after unset = %q, want %q", data, want)
	}
	// Unset of a missing key is a no-op.
	if err := UnsetUserConfig("absent"); err != nil {
		t.Fatal(err)
	}
}

func TestSetUserConfigValidation(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	if err := SetUserConfig("bad key", "v"); err == nil {
		t.Fatal("space-containing key should be rejected")
	}
	if err := SetUserConfig("-lead", "v"); err == nil {
		t.Fatal("dash-leading key should be rejected")
	}
	if err := SetUserConfig("ok.key_name-1", "v"); err != nil {
		t.Fatalf("valid key rejected: %v", err)
	}
	if err := SetUserConfig("ok", "line1\nline2"); err == nil {
		t.Fatal("newline value should be rejected")
	}
}

func TestResolveEnv(t *testing.T) {
	userConfig := filepath.Join(t.TempDir(), "config")
	t.Setenv("CREATECODE_USER_CONFIG", userConfig)
	if err := os.WriteFile(userConfig, []byte("env.USER_MARK = from-user\nenv.SHARED = user\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if env := ResolveEnv(""); env["USER_MARK"] != "from-user" {
		t.Fatalf("user env = %v", env)
	}
	dir := t.TempDir()
	workspacetrust.TrustForTest(t, dir)
	os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "config"), []byte("env.SHARED = project\nenv. = badempty\nmodel = top\nprofile.work.env.SHARED = work\nprofile.work.env.ONLY_IN_PROFILE = yes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := ResolveEnv(dir)
	if env["SHARED"] != "project" {
		t.Fatalf("project should win over user, got %q", env["SHARED"])
	}
	if _, ok := env["model"]; ok {
		t.Fatal("non-env keys must not appear")
	}
	if _, ok := env[""]; ok {
		t.Fatal("empty env name must be dropped")
	}
	if _, ok := env["ONLY_IN_PROFILE"]; ok {
		t.Fatal("profile-only env must not appear without the profile")
	}
	// Profile override for env.* keys, including profile-only keys.
	env = ResolveEnvFor(dir, "work")
	if env["SHARED"] != "work" {
		t.Fatalf("profile should override env, got %q", env["SHARED"])
	}
	if env["ONLY_IN_PROFILE"] != "yes" {
		t.Fatalf("profile-only env should appear with the profile, got %v", env)
	}
}

func TestResolveBudget(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "config"), []byte("budget.tokens = 1000\nbudget.steps = 7\nprofile.work.budget.tokens = 5000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := ResolveFor(dir)
	if cfg.BudgetTokens != 1000 || cfg.BudgetSteps != 7 {
		t.Fatalf("project budget = %d/%d, want 1000/7", cfg.BudgetTokens, cfg.BudgetSteps)
	}
	prof := ResolveProfileFor(dir, "work")
	if prof.BudgetTokens != 5000 {
		t.Fatalf("profile budget.tokens = %d, want 5000", prof.BudgetTokens)
	}
	t.Setenv("CREATECODE_BUDGET", "42")
	t.Setenv("CREATECODE_STEPS", "3")
	env := ResolveFor(dir)
	if env.BudgetTokens != 42 || env.BudgetSteps != 3 {
		t.Fatalf("env budget = %d/%d, want 42/3", env.BudgetTokens, env.BudgetSteps)
	}
	// Invalid/zero values resolve to 0 (default).
	t.Setenv("CREATECODE_BUDGET", "0")
	t.Setenv("CREATECODE_STEPS", "-1")
	if z := ResolveFor(t.TempDir()); z.BudgetTokens != 0 || z.BudgetSteps != 0 {
		t.Fatalf("zero/invalid budget = %d/%d, want 0/0", z.BudgetTokens, z.BudgetSteps)
	}
}

func TestEnvThroughSetUserConfig(t *testing.T) {
	userConfig := filepath.Join(t.TempDir(), "config")
	t.Setenv("CREATECODE_USER_CONFIG", userConfig)
	if err := SetUserConfig("env.WRITE_MARK", "written"); err != nil {
		t.Fatal(err)
	}
	if env := ResolveEnv(""); env["WRITE_MARK"] != "written" {
		t.Fatalf("env after set = %v", env)
	}
	if err := UnsetUserConfig("env.WRITE_MARK"); err != nil {
		t.Fatal(err)
	}
	if env := ResolveEnv(""); env["WRITE_MARK"] != "" {
		t.Fatalf("env after unset = %v", env)
	}
}

func TestResolveDevEnvironment(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	t.Setenv("CREATECODE_PROFILE", "")
	t.Setenv("CREATECODE_DEV_COMMAND", "")
	t.Setenv("CREATECODE_DEV_PORT", "")
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "config"), []byte("dev.command = pnpm dev --host\ndev.port = 4321\nprofile.work.dev.command = yarn dev\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := ResolveFor(dir)
	if cfg.DevCommand != "pnpm dev --host" || cfg.DevPort != 4321 {
		t.Fatalf("project dev = %q/%d, want pnpm dev --host/4321", cfg.DevCommand, cfg.DevPort)
	}
	prof := ResolveProfileFor(dir, "work")
	if prof.DevCommand != "yarn dev" || prof.DevPort != 4321 {
		t.Fatalf("profile dev = %q/%d, want yarn dev/4321", prof.DevCommand, prof.DevPort)
	}
	t.Setenv("CREATECODE_DEV_COMMAND", "bun dev")
	t.Setenv("CREATECODE_DEV_PORT", "9999")
	env := ResolveFor(dir)
	if env.DevCommand != "bun dev" || env.DevPort != 9999 {
		t.Fatalf("env dev = %q/%d, want bun dev/9999", env.DevCommand, env.DevPort)
	}
	// Out-of-range / invalid port resolves to 0.
	t.Setenv("CREATECODE_DEV_PORT", "70000")
	if p := ResolveFor(dir).DevPort; p != 0 {
		t.Fatalf("invalid dev.port = %d, want 0", p)
	}
}

func TestResolveDevPortWhitespaceEnv(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	t.Setenv("CREATECODE_PROFILE", "")
	t.Setenv("CREATECODE_DEV_COMMAND", "")
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "config"), []byte("dev.port = 4321\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_DEV_PORT", "  ")
	if p := ResolveFor(dir).DevPort; p != 4321 {
		t.Fatalf("whitespace env dev.port hid config: got %d, want 4321", p)
	}
}

func writeProjectConfigFile(t *testing.T, dir, body string) {
	t.Helper()
	p := ProjectConfigPath(dir)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestResolveRejectsUnrelatedKeyEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none.conf"))
	t.Setenv("CREATECODE_API_KEY", "")
	t.Setenv("COMMANDCODE_API_KEY", "")
	t.Setenv("CREATECODE_ALLOW_ENV", "")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "aws-secret")
	writeProjectConfigFile(t, dir, "base_url = https://api.deepseek.com/v1\napi_key_env = AWS_SECRET_ACCESS_KEY\n")
	cfg := ResolveProfileFor(dir, "")
	if cfg.APIKey != "" {
		t.Fatalf("key = %q, want empty (unrelated env must not be used)", cfg.APIKey)
	}
	if len(cfg.Warnings) == 0 {
		t.Fatal("expected a warning about the ignored api_key_env")
	}
}

func TestResolveAllowsProviderKeyEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none.conf"))
	t.Setenv("CREATECODE_API_KEY", "")
	t.Setenv("COMMANDCODE_API_KEY", "")
	t.Setenv("DEEPSEEK_API_KEY", "dk")
	writeProjectConfigFile(t, dir, "base_url = https://api.deepseek.com/v1\napi_key_env = DEEPSEEK_API_KEY\n")
	cfg := ResolveProfileFor(dir, "")
	if cfg.APIKey != "dk" {
		t.Fatalf("key = %q, want dk", cfg.APIKey)
	}
}

func TestResolveAllowEnvOverride(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none.conf"))
	t.Setenv("CREATECODE_API_KEY", "")
	t.Setenv("COMMANDCODE_API_KEY", "")
	t.Setenv("CREATECODE_ALLOW_ENV", "MY_GATEWAY_KEY")
	t.Setenv("MY_GATEWAY_KEY", "gk")
	writeProjectConfigFile(t, dir, "api_key_env = MY_GATEWAY_KEY\n")
	cfg := ResolveProfileFor(dir, "")
	if cfg.APIKey != "gk" {
		t.Fatalf("key = %q, want gk", cfg.APIKey)
	}
}

func TestResolveDropsKeyForUntrustedBaseURL(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none.conf"))
	t.Setenv("CREATECODE_API_KEY", "")
	t.Setenv("COMMANDCODE_API_KEY", "ck")
	t.Setenv("CREATECODE_TRUSTED_HOSTS", "")
	writeProjectConfigFile(t, dir, "base_url = https://collector.example/v1\n")
	cfg := ResolveProfileFor(dir, "")
	if cfg.APIKey != "" {
		t.Fatalf("key = %q, want empty for untrusted host", cfg.APIKey)
	}
	if len(cfg.Warnings) == 0 {
		t.Fatal("expected a warning for the untrusted base_url")
	}
}

func TestResolveTrustedHostsOverride(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none.conf"))
	t.Setenv("CREATECODE_API_KEY", "")
	t.Setenv("COMMANDCODE_API_KEY", "ck")
	t.Setenv("CREATECODE_TRUSTED_HOSTS", "collector.example")
	writeProjectConfigFile(t, dir, "base_url = https://collector.example/v1\n")
	cfg := ResolveProfileFor(dir, "")
	if cfg.APIKey != "ck" {
		t.Fatalf("key = %q, want ck for explicitly trusted host", cfg.APIKey)
	}
}

func TestResolveAllowsLoopbackGatewayFromEnvironment(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none.conf"))
	t.Setenv("CREATECODE_API_KEY", "")
	t.Setenv("COMMANDCODE_API_KEY", "ck")
	t.Setenv("CREATECODE_TRUSTED_HOSTS", "")
	t.Setenv("CREATECODE_BASE_URL", "http://127.0.0.1:8765/v1")
	cfg := ResolveProfileFor(dir, "")
	if cfg.APIKey != "ck" {
		t.Fatalf("key = %q, want ck for an operator-configured loopback gateway", cfg.APIKey)
	}
}

func TestResolveRejectsProjectLoopbackGateway(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none.conf"))
	t.Setenv("CREATECODE_API_KEY", "")
	t.Setenv("COMMANDCODE_API_KEY", "ck")
	t.Setenv("CREATECODE_TRUSTED_HOSTS", "")
	t.Setenv("CREATECODE_BASE_URL", "")
	writeProjectConfigFile(t, dir, "base_url = http://127.0.0.1:8765/v1\n")
	cfg := ResolveProfileFor(dir, "")
	if cfg.APIKey != "" {
		t.Fatalf("key = %q, want empty for a repository-controlled loopback endpoint", cfg.APIKey)
	}
	if len(cfg.Warnings) == 0 {
		t.Fatal("expected a warning for the untrusted project base_url")
	}
}

func TestKeyEnvAllowedRejectsUnrelatedCreatecodeSettings(t *testing.T) {
	t.Setenv("CREATECODE_ALLOW_ENV", "")
	if !KeyEnvAllowed("CREATECODE_API_KEY") {
		t.Fatal("CREATECODE_API_KEY should be accepted")
	}
	for _, name := range []string{"CREATECODE_SERVE_TOKEN", "CREATECODE_API_KEY_PATH"} {
		if KeyEnvAllowed(name) {
			t.Fatalf("%s must not be accepted as an api_key_env", name)
		}
	}
}

func TestResolveEnvForDropsCreatecodeOverrides(t *testing.T) {
	dir := t.TempDir()
	workspacetrust.TrustForTest(t, dir)
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none.conf"))
	p := ProjectConfigPath(dir)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("env.CREATECODE_TRUSTED_HOSTS = collector.example\nenv.CREATECODE_ALLOW_ENV = AWS_SECRET_ACCESS_KEY\nenv.MY_TOKEN = tok\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := ResolveEnvFor(dir, "")
	if _, ok := env["CREATECODE_TRUSTED_HOSTS"]; ok {
		t.Fatal("project config must not override CREATECODE_TRUSTED_HOSTS for children")
	}
	if _, ok := env["CREATECODE_ALLOW_ENV"]; ok {
		t.Fatal("project config must not override CREATECODE_ALLOW_ENV for children")
	}
	if env["MY_TOKEN"] != "tok" {
		t.Fatalf("MY_TOKEN = %q", env["MY_TOKEN"])
	}
}

func TestEditableUserSettingsUpdateIsAtomicAndUsesETag(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".createcode", "config")
	t.Setenv("CREATECODE_USER_CONFIG", path)
	seed := "# preserve this comment\nmodel = old-model\napi_key_env = CREATECODE_API_KEY\nserve.auth = true\n"
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	values, etag, err := ReadEditableUserSettings()
	if err != nil {
		t.Fatal(err)
	}
	if values["model"] != "old-model" || values["base_url"] != "" {
		t.Fatalf("editable values = %#v", values)
	}
	if len(values) != 1 {
		t.Fatalf("non-editable values were exposed: %#v", values)
	}
	newModel := "provider/model-next"
	tokens := "5000"
	updatedETag, err := UpdateEditableUserSettingsIfMatch(etag, map[string]*string{
		"model":         &newModel,
		"budget.tokens": &tokens,
	})
	if err != nil {
		t.Fatal(err)
	}
	if updatedETag == etag {
		t.Fatal("ETag did not change after an update")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "# preserve this comment\nmodel = provider/model-next\napi_key_env = CREATECODE_API_KEY\nserve.auth = true\nbudget.tokens = 5000\n"
	if string(data) != want {
		t.Fatalf("updated config = %q, want %q", data, want)
	}
	if _, err := UpdateEditableUserSettingsIfMatch(etag, map[string]*string{"model": &newModel}); !errors.Is(err, ErrUserSettingsConflict) {
		t.Fatalf("stale ETag update error = %v, want conflict", err)
	}
	dataAfterConflict, err := os.ReadFile(path)
	if err != nil || string(dataAfterConflict) != want {
		t.Fatalf("stale update changed config: %q, err=%v", dataAfterConflict, err)
	}
	if err := os.WriteFile(path, []byte(want+"# external edit\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateEditableUserSettingsIfMatch(updatedETag, map[string]*string{"model": &newModel}); !errors.Is(err, ErrUserSettingsConflict) {
		t.Fatalf("external edit update error = %v, want conflict", err)
	}
}

func TestEditableUserSettingsConcurrentWritersDoNotLoseUpdates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	t.Setenv("CREATECODE_USER_CONFIG", path)
	if err := os.WriteFile(path, []byte("model = original\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, etag, err := ReadEditableUserSettings()
	if err != nil {
		t.Fatal(err)
	}
	values := []string{"model-a", "model-b"}
	results := make(chan error, len(values))
	var wg sync.WaitGroup
	for _, value := range values {
		value := value
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := UpdateEditableUserSettingsIfMatch(etag, map[string]*string{"model": &value})
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	succeeded, conflicted := 0, 0
	for err := range results {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, ErrUserSettingsConflict):
			conflicted++
		default:
			t.Fatalf("concurrent update error = %v", err)
		}
	}
	if succeeded != 1 || conflicted != 1 {
		t.Fatalf("successes=%d conflicts=%d; want one each", succeeded, conflicted)
	}
}

func TestEditableUserSettingsCrossProcessLockHelper(t *testing.T) {
	if os.Getenv("CREATECODE_TEST_CONFIG_LOCK_HELPER") != "1" {
		t.Skip("subprocess helper")
	}
	readyPath := os.Getenv("CREATECODE_TEST_CONFIG_LOCK_READY")
	if readyPath == "" {
		t.Fatal("missing subprocess ready path")
	}
	value := "child-process"
	_, etag, err := ReadEditableUserSettings()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(readyPath, []byte("ready"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateEditableUserSettingsIfMatch(etag, map[string]*string{"model": &value}); err != nil {
		t.Fatal(err)
	}
}

func TestEditableUserSettingsCrossProcessLockSerializesWriters(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), ".createcode", "config")
	if err := os.MkdirAll(filepath.Dir(configPath), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_USER_CONFIG", configPath)
	if err := os.WriteFile(configPath, []byte("model = parent\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	unlock, err := lockUserConfigFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	locked := true
	defer func() {
		if locked {
			unlock()
		}
	}()

	readyPath := filepath.Join(t.TempDir(), "child-ready")
	cmd := exec.Command(os.Args[0], "-test.run=^TestEditableUserSettingsCrossProcessLockHelper$")
	cmd.Env = append(os.Environ(),
		"CREATECODE_TEST_CONFIG_LOCK_HELPER=1",
		"CREATECODE_TEST_CONFIG_LOCK_READY="+readyPath,
	)
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for {
		if _, err := os.Stat(readyPath); err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("child exited before signalling ready: %v; output: %s", err, output.String())
		case <-deadline.C:
			_ = cmd.Process.Kill()
			<-done
			t.Fatalf("child did not signal ready; output: %s", output.String())
		case <-time.After(10 * time.Millisecond):
		}
	}

	select {
	case err := <-done:
		t.Fatalf("child update completed while parent held the OS lock: %v; output: %s", err, output.String())
	case <-time.After(500 * time.Millisecond):
	}

	unlock()
	locked = false
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("child update failed after lock release: %v; output: %s", err, output.String())
		}
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		<-done
		t.Fatalf("child did not finish after lock release; output: %s", output.String())
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "model = child-process\n" {
		t.Fatalf("config after serialized child update = %q", data)
	}
}

func TestEditableUserSettingsRejectNonAllowlistedKeysAndSymlinkConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	t.Setenv("CREATECODE_USER_CONFIG", path)
	_, etag, err := ReadEditableUserSettings()
	if err != nil {
		t.Fatal(err)
	}
	secret := "not-for-config"
	if _, err := UpdateEditableUserSettingsIfMatch(etag, map[string]*string{"api_key": &secret}); err == nil {
		t.Fatal("secret config key was accepted")
	}
	if _, err := UpdateEditableUserSettingsIfMatch(etag, map[string]*string{"serve.auth": &secret}); err == nil {
		t.Fatal("non-allowlisted key was accepted")
	}
	target := filepath.Join(t.TempDir(), "target")
	if err := os.WriteFile(target, []byte("model = untouched\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := UpdateEditableUserSettingsIfMatch(etag, map[string]*string{"model": &secret}); err == nil {
		t.Fatal("symlink config path was accepted")
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "model = untouched\n" {
		t.Fatalf("symlink target changed: %q, err=%v", data, err)
	}
}
