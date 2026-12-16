package providerpreset

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/config"
)

func isolatePresetEnv(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config")
	t.Setenv("CREATECODE_USER_CONFIG", configPath)
	t.Setenv("CREATECODE_SECRETS", filepath.Join(dir, "secrets.json"))
	t.Setenv("COMMANDCODE_API_KEY", "")
	return configPath
}

func TestPresetCatalogIncludesNewProviders(t *testing.T) {
	isolatePresetEnv(t)
	presets := All()
	byID := map[string]Preset{}
	for _, p := range presets {
		byID[p.ID] = p
	}
	expected := map[string]struct{ name, baseURL, keyURL, protocol string }{
		"nvidia":       {"NVIDIA", "https://integrate.api.nvidia.com/v1", "https://build.nvidia.com/settings/api-keys", "openai"},
		"huggingface":  {"Hugging Face", "https://router.huggingface.co/v1", "https://huggingface.co/settings/tokens", "openai"},
		"together":     {"Together AI", "https://api.together.xyz/v1", "https://api.together.ai/settings/api-keys", "openai"},
		"fireworks":    {"Fireworks AI", "https://api.fireworks.ai/inference/v1", "https://app.fireworks.ai/settings/users/api-keys", "openai"},
		"deepinfra":    {"DeepInfra", "https://api.deepinfra.com/v1/openai", "https://deepinfra.com/dash/api_keys", "openai"},
		"zai":          {"Z.AI", "https://api.z.ai/api/paas/v4", "https://z.ai/manage-apikey/apikey-list", "openai"},
		"alibaba":      {"Alibaba Cloud", "https://dashscope-intl.aliyuncs.com/compatible-mode/v1", "https://modelstudio.console.alibabacloud.com/", "openai"},
		"minimax":      {"MiniMax", "https://api.minimax.io/v1", "https://platform.minimax.io/user-center/basic-information/interface-key", "openai"},
		"opencode":     {"OpenCode", "https://opencode.ai/inference/openai/v1", "https://opencode.ai/auth", "openai"},
		"vercel":       {"Vercel AI Gateway", "https://ai-gateway.vercel.sh/v1", "https://vercel.com/dashboard", "openai"},
		"cohere":       {"Cohere", "https://api.cohere.ai/compatibility/v1", "https://dashboard.cohere.com/api-keys", "openai"},
		"siliconflow":  {"SiliconFlow", "https://api.siliconflow.com/v1", "https://cloud.siliconflow.com/account/ak", "openai"},
		"ollama-cloud": {"Ollama Cloud", "https://ollama.com/v1", "https://ollama.com/settings/keys", "openai"},
		"novita":       {"Novita AI", "https://api.novita.ai/openai/v1", "https://novita.ai/settings/key-management", "openai"},
		"baseten":      {"Baseten", "https://inference.baseten.co/v1", "https://app.baseten.co/settings/api_keys", "openai"},
		"nebius":       {"Nebius Token Factory", "https://api.tokenfactory.nebius.com/v1", "https://tokenfactory.nebius.com/", "openai"},
		"sambanova":    {"SambaNova", "https://api.sambanova.ai/v1", "https://cloud.sambanova.ai/apis", "openai"},
	}
	for id, want := range expected {
		p, ok := byID[id]
		if !ok {
			t.Fatalf("missing preset %s", id)
		}
		if p.Name != want.name || p.BaseURL != want.baseURL || p.KeyURL != want.keyURL || p.Protocol != want.protocol || p.KeyName != id || p.Model != "" {
			t.Errorf("preset %s = %+v", id, p)
		}
	}
	if !byID["commandcode"].PublicList {
		t.Error("commandcode must be PublicList")
	}
	for _, id := range []string{"nvidia", "ollama-cloud", "novita", "sambanova"} {
		if !byID[id].PublicList {
			t.Errorf("%s must be PublicList", id)
		}
	}
	if byID["huggingface"].KeyCheckURL != "https://huggingface.co/api/whoami-v2" {
		t.Errorf("huggingface key check URL = %q", byID["huggingface"].KeyCheckURL)
	}
	if byID["anthropic"].Protocol != "anthropic" || byID["gemini"].Protocol != "gemini" {
		t.Error("native preset protocols wrong")
	}
}

func TestAvailableFindInUseAndRefs(t *testing.T) {
	configPath := isolatePresetEnv(t)
	encoded, err := config.EncodeCustomProviders([]config.CustomProvider{{ID: "local", Name: "Local", BaseURL: "https://Local.Example/v1/", Protocol: "openai"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := config.SetUserConfig("providers.custom", encoded); err != nil {
		t.Fatal(err)
	}
	_ = configPath
	p, ok := Find("local")
	if !ok || !p.Custom || p.KeyName != "custom-local" || p.Model != "" {
		t.Fatalf("Find custom = %+v, %v", p, ok)
	}
	if _, ok := Find("deepseek"); !ok {
		t.Fatal("Find missed built-in preset")
	}
	if got, ok := InUse(config.Config{BaseURL: "HTTPS://local.example/v1/"}); !ok || got.ID != "local" {
		t.Fatalf("InUse = %+v, %v", got, ok)
	}
	if provider, model := SplitRef("deepseek::deepseek-flash"); provider != "deepseek" || model != "deepseek-flash" {
		t.Fatalf("SplitRef = %q / %q", provider, model)
	}
	if provider, model := SplitRef("plain"); provider != "" || model != "plain" {
		t.Fatalf("SplitRef plain = %q / %q", provider, model)
	}
	if Ref("deepseek", "x") != "deepseek::x" || Ref("", "x") != "x" {
		t.Fatal("Ref wrong")
	}
	if Plain(config.Config{BaseURL: "https://api.deepseek.com"}, "deepseek::m") != "m" {
		t.Fatal("Plain did not strip the provider in use")
	}
	if Plain(config.Config{BaseURL: "https://api.deepseek.com"}, "openai::m") != "openai::m" {
		t.Fatal("Plain stripped another provider")
	}
}

func TestApplyRefs(t *testing.T) {
	isolatePresetEnv(t)
	encoded, _ := config.EncodeCustomProviders([]config.CustomProvider{{ID: "local", Name: "Local", BaseURL: "http://localhost:1234/v1", Protocol: "openai"}})
	if err := config.SetUserConfig("providers.custom", encoded); err != nil {
		t.Fatal(err)
	}
	if _, err := config.ReplaceSecretKey("custom-local", "local-key"); err != nil {
		t.Fatal(err)
	}
	if _, err := config.ReplaceSecretKey("deepseek", "deep-key"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_API_KEY", "shared-env")
	t.Setenv("COMMANDCODE_API_KEY", "command-env")

	base := config.Config{BaseURL: config.DefaultBaseURL, Model: "local::model-a"}
	got, err := Apply(base)
	if err != nil {
		t.Fatal(err)
	}
	if got.BaseURL != "http://localhost:1234/v1" || got.Model != "model-a" || got.KeyProvider != "custom-local" || got.APIKey != "local-key" || !got.NoKeyNeeded {
		t.Fatalf("applied custom = %+v", got)
	}
	stripOnly := got
	stripOnly.Model = "local::model-b"
	got, err = Apply(stripOnly)
	if err != nil || got.Model != "model-b" || got.APIKey != "local-key" {
		t.Fatalf("already in use = %+v, %v", got, err)
	}

	got, err = Apply(config.Config{BaseURL: config.DefaultBaseURL, Model: "deepseek::deepseek-flash"})
	if err != nil {
		t.Fatal(err)
	}
	if got.BaseURL != "https://api.deepseek.com" || got.Model != "deepseek-flash" || got.KeyProvider != "deepseek" || got.APIKey != "deep-key" || got.NoKeyNeeded {
		t.Fatalf("applied built-in = %+v", got)
	}

	got, err = Apply(config.Config{BaseURL: "https://api.deepseek.com", Model: "commandcode::deepseek/deepseek-v4.1-flash"})
	if err != nil || got.APIKey != "command-env" || got.BaseURL != config.DefaultBaseURL {
		t.Fatalf("applied commandcode = %+v, %v", got, err)
	}

	if _, err := Apply(config.Config{BaseURL: config.DefaultBaseURL, Model: "missing::x"}); err == nil || !strings.Contains(err.Error(), "not connected") {
		t.Fatalf("unknown provider err = %v", err)
	}
	if _, err := Apply(config.Config{BaseURL: config.DefaultBaseURL, Model: "openai::gpt-6.1-sol"}); err == nil || !strings.Contains(err.Error(), "not connected") {
		t.Fatalf("built-in without key err = %v", err)
	}
	if got, err := Apply(config.Config{BaseURL: config.DefaultBaseURL, Model: "plain"}); err != nil || got.Model != "plain" || got.BaseURL != config.DefaultBaseURL {
		t.Fatalf("plain model changed = %+v, %v", got, err)
	}
}
