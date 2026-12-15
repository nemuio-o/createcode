package providerpreset

import "github.com/nemuio-o/createcode/internal/config"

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
	KeyName   string `json:"-"`
	// KeyCheckURL is set when the model list is public, so listing models would
	// not prove that the key works.
	KeyCheckURL string `json:"-"`
}

func All() []Preset {
	return []Preset{
		{ID: "commandcode", Name: "CreateCode", BaseURL: config.DefaultBaseURL, Model: config.DefaultModel, ModelName: "V4.1 Flash", KeyURL: "https://commandcode.ai/studio/", KeyName: config.DefaultSecretName},
		{ID: "deepseek", Name: "DeepSeek", BaseURL: "https://api.deepseek.com", Model: "deepseek-flash", ModelName: "DeepSeek V4.1 Flash", KeyURL: "https://platform.deepseek.com/api_keys", KeyName: "deepseek"},
		{ID: "openai", Name: "OpenAI", BaseURL: "https://api.openai.com/v1", Model: "gpt-6.1-sol", ModelName: "GPT-6.1 Sol", KeyURL: "https://platform.openai.com/api-keys", KeyName: "openai"},
		{ID: "anthropic", Name: "Anthropic", BaseURL: "https://api.anthropic.com", Model: "claude-sonnet-5", ModelName: "Claude Sonnet 5", KeyURL: "https://console.anthropic.com/settings/keys", KeyName: "anthropic"},
		{ID: "gemini", Name: "Google Gemini", BaseURL: "https://generativelanguage.googleapis.com", Model: "gemini-3.8-flash", ModelName: "Gemini 3.8 Flash", KeyURL: "https://aistudio.google.com/app/apikey", KeyName: "gemini"},
		{ID: "openrouter", Name: "OpenRouter", BaseURL: "https://openrouter.ai/api/v1", KeyURL: "https://openrouter.ai/settings/keys", KeyName: "openrouter", KeyCheckURL: "https://openrouter.ai/api/v1/key"},
		{ID: "xai", Name: "xAI", BaseURL: "https://api.x.ai/v1", KeyURL: "https://console.x.ai/", KeyName: "xai"},
		{ID: "mistral", Name: "Mistral AI", BaseURL: "https://api.mistral.ai/v1", KeyURL: "https://console.mistral.ai/api-keys", KeyName: "mistral"},
		{ID: "groq", Name: "Groq", BaseURL: "https://api.groq.com/openai/v1", KeyURL: "https://console.groq.com/keys", KeyName: "groq"},
		{ID: "cerebras", Name: "Cerebras", BaseURL: "https://api.cerebras.ai/v1", KeyURL: "https://cloud.cerebras.ai/", KeyName: "cerebras"},
		{ID: "moonshot", Name: "Moonshot AI", BaseURL: "https://api.moonshot.ai/v1", KeyURL: "https://platform.moonshot.ai/console/api-keys", KeyName: "moonshot"},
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

func Find(id string) (Preset, bool) {
	for _, preset := range All() {
		if preset.ID == id {
			return preset, true
		}
	}
	return Preset{}, false
}
