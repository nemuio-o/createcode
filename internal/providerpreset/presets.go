// Package providerpreset contains the supported first-party provider choices
// used by onboarding. Defaults here are intentionally small and explicit;
// model catalogs remain discoverable after setup.
package providerpreset

import "github.com/nemuio-o/createcode/internal/config"

type Preset struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	BaseURL   string `json:"baseURL"`
	Model     string `json:"model"`
	ModelName string `json:"modelName"`
	KeyURL    string `json:"keyURL,omitempty"`
	KeyName   string `json:"-"`
}

func All() []Preset {
	return []Preset{
		{ID: "commandcode", Name: "CreateCode", BaseURL: config.DefaultBaseURL, Model: config.DefaultModel, ModelName: "V4.1 Flash", KeyURL: "https://commandcode.ai/studio/", KeyName: config.DefaultSecretName},
		{ID: "deepseek", Name: "DeepSeek", BaseURL: "https://api.deepseek.com", Model: "deepseek-flash", ModelName: "DeepSeek V4.1 Flash", KeyURL: "https://platform.deepseek.com/api_keys", KeyName: "deepseek"},
		{ID: "openai", Name: "OpenAI", BaseURL: "https://api.openai.com/v1", Model: "gpt-6.1-sol", ModelName: "GPT-6.1 Sol", KeyURL: "https://platform.openai.com/api-keys", KeyName: "openai"},
		{ID: "anthropic", Name: "Anthropic", BaseURL: "https://api.anthropic.com", Model: "claude-sonnet-5", ModelName: "Claude Sonnet 5", KeyURL: "https://console.anthropic.com/settings/keys", KeyName: "anthropic"},
		{ID: "gemini", Name: "Google Gemini", BaseURL: "https://generativelanguage.googleapis.com", Model: "gemini-3.8-flash", ModelName: "Gemini 3.8 Flash", KeyURL: "https://aistudio.google.com/app/apikey", KeyName: "gemini"},
	}
}

func Find(id string) (Preset, bool) {
	for _, preset := range All() {
		if preset.ID == id {
			return preset, true
		}
	}
	return Preset{}, false
}
