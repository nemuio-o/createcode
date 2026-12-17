package providerpreset

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/nemuio-o/createcode/internal/config"
)

// Preset is a provider CreateCode can connect to by key alone. Model is empty
// when there is no default worth guessing: the choice comes from the provider's
// own model list after connecting.
type Preset struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	BaseURL   string `json:"baseURL"`
	Model     string `json:"model"`
	ModelName string `json:"modelName"`
	KeyURL    string `json:"keyURL,omitempty"`
	Protocol  string `json:"protocol"`
	// KeyCheckURL is set when the model list is public, so listing models would
	// not prove that the key works.
	KeyCheckURL string `json:"-"`
	PublicList  bool   `json:"-"`
	Custom      bool   `json:"custom"`
	KeyName     string `json:"-"`
}

func All() []Preset {
	return []Preset{
		{ID: "commandcode", Name: "CreateCode", BaseURL: config.DefaultBaseURL, Model: config.DefaultModel, ModelName: "V4.1 Flash", KeyURL: "https://commandcode.ai/studio/", Protocol: "openai", PublicList: true, KeyName: config.DefaultSecretName},
		{ID: "deepseek", Name: "DeepSeek", BaseURL: "https://api.deepseek.com", Model: "deepseek-flash", ModelName: "DeepSeek V4.1 Flash", KeyURL: "https://platform.deepseek.com/api_keys", Protocol: "openai", KeyName: "deepseek"},
		{ID: "openai", Name: "OpenAI", BaseURL: "https://api.openai.com/v1", Model: "gpt-6.1-sol", ModelName: "GPT-6.1 Sol", KeyURL: "https://platform.openai.com/api-keys", Protocol: "openai", KeyName: "openai"},
		{ID: "anthropic", Name: "Anthropic", BaseURL: "https://api.anthropic.com", Model: "claude-sonnet-5", ModelName: "Claude Sonnet 5", KeyURL: "https://console.anthropic.com/settings/keys", Protocol: "anthropic", KeyName: "anthropic"},
		{ID: "gemini", Name: "Google Gemini", BaseURL: "https://generativelanguage.googleapis.com", Model: "gemini-3.8-flash", ModelName: "Gemini 3.8 Flash", KeyURL: "https://aistudio.google.com/app/apikey", Protocol: "gemini", KeyName: "gemini"},
		{ID: "openrouter", Name: "OpenRouter", BaseURL: "https://openrouter.ai/api/v1", KeyURL: "https://openrouter.ai/settings/keys", Protocol: "openai", KeyName: "openrouter", KeyCheckURL: "https://openrouter.ai/api/v1/key"},
		{ID: "xai", Name: "xAI", BaseURL: "https://api.x.ai/v1", KeyURL: "https://console.x.ai/", Protocol: "openai", KeyName: "xai"},
		{ID: "mistral", Name: "Mistral AI", BaseURL: "https://api.mistral.ai/v1", KeyURL: "https://console.mistral.ai/api-keys", Protocol: "openai", KeyName: "mistral"},
		{ID: "groq", Name: "Groq", BaseURL: "https://api.groq.com/openai/v1", KeyURL: "https://console.groq.com/keys", Protocol: "openai", KeyName: "groq"},
		{ID: "cerebras", Name: "Cerebras", BaseURL: "https://api.cerebras.ai/v1", KeyURL: "https://cloud.cerebras.ai/", Protocol: "openai", KeyName: "cerebras"},
		{ID: "moonshot", Name: "Moonshot AI", BaseURL: "https://api.moonshot.ai/v1", KeyURL: "https://platform.moonshot.ai/console/api-keys", Protocol: "openai", KeyName: "moonshot"},
		{ID: "nvidia", Name: "NVIDIA", BaseURL: "https://integrate.api.nvidia.com/v1", KeyURL: "https://build.nvidia.com/settings/api-keys", Protocol: "openai", PublicList: true, KeyName: "nvidia"},
		{ID: "huggingface", Name: "Hugging Face", BaseURL: "https://router.huggingface.co/v1", KeyURL: "https://huggingface.co/settings/tokens", Protocol: "openai", KeyCheckURL: "https://huggingface.co/api/whoami-v2", KeyName: "huggingface"},
		{ID: "together", Name: "Together AI", BaseURL: "https://api.together.xyz/v1", KeyURL: "https://api.together.ai/settings/api-keys", Protocol: "openai", KeyName: "together"},
		{ID: "fireworks", Name: "Fireworks AI", BaseURL: "https://api.fireworks.ai/inference/v1", KeyURL: "https://app.fireworks.ai/settings/users/api-keys", Protocol: "openai", KeyName: "fireworks"},
		{ID: "deepinfra", Name: "DeepInfra", BaseURL: "https://api.deepinfra.com/v1/openai", KeyURL: "https://deepinfra.com/dash/api_keys", Protocol: "openai", KeyName: "deepinfra"},
		{ID: "zai", Name: "Z.AI", BaseURL: "https://api.z.ai/api/paas/v4", KeyURL: "https://z.ai/manage-apikey/apikey-list", Protocol: "openai", KeyName: "zai"},
		{ID: "alibaba", Name: "Alibaba Cloud", BaseURL: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1", KeyURL: "https://modelstudio.console.alibabacloud.com/", Protocol: "openai", KeyName: "alibaba"},
		{ID: "minimax", Name: "MiniMax", BaseURL: "https://api.minimax.io/v1", KeyURL: "https://platform.minimax.io/user-center/basic-information/interface-key", Protocol: "openai", KeyName: "minimax"},
		{ID: "opencode", Name: "OpenCode", BaseURL: "https://opencode.ai/inference/openai/v1", KeyURL: "https://opencode.ai/auth", Protocol: "openai", KeyName: "opencode"},
		{ID: "vercel", Name: "Vercel AI Gateway", BaseURL: "https://ai-gateway.vercel.sh/v1", KeyURL: "https://vercel.com/dashboard", Protocol: "openai", KeyName: "vercel"},
		{ID: "cohere", Name: "Cohere", BaseURL: "https://api.cohere.ai/compatibility/v1", KeyURL: "https://dashboard.cohere.com/api-keys", Protocol: "openai", KeyName: "cohere"},
		{ID: "siliconflow", Name: "SiliconFlow", BaseURL: "https://api.siliconflow.com/v1", KeyURL: "https://cloud.siliconflow.com/account/ak", Protocol: "openai", KeyName: "siliconflow"},
		{ID: "ollama-cloud", Name: "Ollama Cloud", BaseURL: "https://ollama.com/v1", KeyURL: "https://ollama.com/settings/keys", Protocol: "openai", PublicList: true, KeyName: "ollama-cloud"},
		{ID: "novita", Name: "Novita AI", BaseURL: "https://api.novita.ai/openai/v1", KeyURL: "https://novita.ai/settings/key-management", Protocol: "openai", PublicList: true, KeyName: "novita"},
		{ID: "baseten", Name: "Baseten", BaseURL: "https://inference.baseten.co/v1", KeyURL: "https://app.baseten.co/settings/api_keys", Protocol: "openai", KeyName: "baseten"},
		{ID: "nebius", Name: "Nebius Token Factory", BaseURL: "https://api.tokenfactory.nebius.com/v1", KeyURL: "https://tokenfactory.nebius.com/", Protocol: "openai", KeyName: "nebius"},
		{ID: "sambanova", Name: "SambaNova", BaseURL: "https://api.sambanova.ai/v1", KeyURL: "https://cloud.sambanova.ai/apis", Protocol: "openai", PublicList: true, KeyName: "sambanova"},
	}
}

// WithDefaultModel lists the presets that can be set up in one step, endpoint
// and model together.
func WithDefaultModel() []Preset {
	var out []Preset
	for _, preset := range All() {
		if preset.Model != "" {
			out = append(out, preset)
		}
	}
	return out
}

func Available() []Preset { return WithCustom(config.CustomProviders()) }

// WithCustom returns the built-in providers followed by the given ones.
func WithCustom(customs []config.CustomProvider) []Preset {
	out := All()
	for _, custom := range customs {
		out = append(out, FromCustom(custom))
	}
	return out
}

func FromCustom(custom config.CustomProvider) Preset {
	return Preset{
		ID: custom.ID, Name: custom.Name, BaseURL: custom.BaseURL, Protocol: custom.Protocol,
		Custom: true, KeyName: custom.KeyName(),
	}
}

// NewID derives an id from a name that none of the given providers uses.
func NewID(name string, taken []Preset) string {
	const limit = 32
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
			b.WriteByte('-')
		}
	}
	base := b.String()
	if len(base) > limit {
		base = base[:limit]
	}
	if base = strings.Trim(base, "-"); base == "" {
		base = "provider"
	}
	used := map[string]bool{}
	for _, preset := range taken {
		used[preset.ID] = true
	}
	id := base
	for n := 2; used[id]; n++ {
		suffix := "-" + strconv.Itoa(n)
		id = strings.TrimRight(base[:min(len(base), limit-len(suffix))], "-") + suffix
	}
	return id
}

func Find(id string) (Preset, bool) {
	for _, preset := range Available() {
		if preset.ID == id {
			return preset, true
		}
	}
	return Preset{}, false
}

func InUse(cfg config.Config) (Preset, bool) { return ForURL(Available(), cfg.BaseURL) }

func ForURL(presets []Preset, baseURL string) (Preset, bool) {
	for _, preset := range presets {
		if config.SameProviderURL(preset.BaseURL, baseURL) {
			return preset, true
		}
	}
	return Preset{}, false
}

func SplitRef(s string) (provider, model string) {
	if i := strings.Index(s, "::"); i >= 0 {
		return s[:i], s[i+2:]
	}
	return "", s
}

func Ref(provider, model string) string {
	if provider == "" {
		return model
	}
	return provider + "::" + model
}

func notConnected(provider string) error {
	return fmt.Errorf("the provider %q for this model is not connected; choose another model", provider)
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

func Apply(cfg config.Config) (config.Config, error) {
	providerID, modelID := SplitRef(cfg.Model)
	if providerID == "" {
		return cfg, nil
	}
	if current, ok := InUse(cfg); ok && current.ID == providerID {
		cfg.Model = modelID
		return cfg, nil
	}
	preset, ok := Find(providerID)
	if !ok {
		return cfg, notConnected(providerID)
	}
	keys, err := config.KeyPool(preset.KeyName)
	if err != nil {
		return cfg, err
	}
	if preset.ID == "commandcode" {
		if env := strings.TrimSpace(os.Getenv("COMMANDCODE_API_KEY")); env != "" {
			keys = append([]string{env}, keys...)
		}
	}
	keys = dedupeKeys(keys)
	if !preset.Custom && len(keys) == 0 {
		return cfg, notConnected(providerID)
	}
	cfg.BaseURL = preset.BaseURL
	cfg.Model = modelID
	cfg.KeyProvider = preset.KeyName
	cfg.APIKeys = keys
	cfg.APIKey = ""
	if len(keys) > 0 {
		cfg.APIKey = keys[0]
	}
	cfg.NoKeyNeeded = preset.Custom
	return cfg, nil
}

func Plain(cfg config.Config, model string) string {
	providerID, modelID := SplitRef(model)
	if providerID == "" {
		return model
	}
	if current, ok := InUse(cfg); ok && current.ID == providerID {
		return modelID
	}
	return model
}
