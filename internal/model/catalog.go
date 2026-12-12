package model

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

type Status string

const (
	StatusVerified Status = "verified-available"

	StatusNotTested Status = "configured-not-tested"

	StatusUnavailable Status = "unavailable"

	StatusLimited Status = "capability-limited"
)

type Model struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Group  string `json:"group"`
	Free   bool   `json:"free"`
	Vision bool   `json:"vision"`
}

var catalog = []Model{

	{ID: "deepseek-flash", Name: "DeepSeek V4.1 Flash", Group: "deepseek", Vision: true},
	{ID: "gpt-6.1-sol", Name: "GPT-6.1 Sol", Group: "openai"},
	{ID: "claude-sonnet-5", Name: "Claude Sonnet 5", Group: "anthropic"},
	{ID: "gemini-3.8-flash", Name: "Gemini 3.8 Flash", Group: "gemini", Vision: true},

	{ID: "deepseek/deepseek-v4-flash", Name: "V4 Flash", Group: "deepseek"},
	{ID: "deepseek/deepseek-v4.1-flash", Name: "V4.1 Flash", Group: "deepseek"},
	{ID: "deepseek/deepseek-v4-pro", Name: "V4 Pro", Group: "deepseek"},
	{ID: "deepseek/deepseek-v4-flash-fast", Name: "V4 Flash Fast", Group: "deepseek"},
	{ID: "deepseek/deepseek-v4.1-flash-fast", Name: "V4.1 Flash Fast", Group: "deepseek"},
	{ID: "deepseek/deepseek-v4-flash-vision-exp", Name: "V4 Flash Vision", Group: "deepseek", Vision: true},

	{ID: "Qwen/Qwen3.8-Max", Name: "3.8 Max", Group: "qwen"},
	{ID: "Qwen/Qwen3.8-Max-0902", Name: "3.8 Max 0902", Group: "qwen"},
	{ID: "Qwen/Qwen3.8-Flash", Name: "3.8 Flash", Group: "qwen"},
	{ID: "Qwen/Qwen3.8-Omni-Flash", Name: "3.8 Omni Flash", Group: "qwen"},
	{ID: "Qwen/Qwen3.8-27B", Name: "3.8 27B", Group: "qwen"},
	{ID: "Qwen/Qwen3.7-Max", Name: "3.7 Max", Group: "qwen"},
	{ID: "Qwen/Qwen3.7-Plus", Name: "3.7 Plus", Group: "qwen"},
	{ID: "Qwen/Qwen3.7-Flash", Name: "3.7 Flash", Group: "qwen"},
	{ID: "Qwen/Qwen3.6-Plus", Name: "3.6 Plus", Group: "qwen"},
	{ID: "Qwen/Qwen3.6-Max-Preview", Name: "3.6 Max Preview", Group: "qwen"},

	{ID: "zai-org/GLM-5.3", Name: "GLM-5.3", Group: "glm"},
	{ID: "z-ai/glm-5.3-flash", Name: "GLM-5.3 Flash", Group: "glm"},
	{ID: "z-ai/glm-5.3-flashx", Name: "GLM-5.3 FlashX", Group: "glm"},
	{ID: "zai-org/GLM-5.2", Name: "GLM-5.2", Group: "glm"},
	{ID: "zai-org/GLM-5.2-Fast", Name: "GLM-5.2 Fast", Group: "glm"},
	{ID: "zai-org/GLM-5.1", Name: "GLM-5.1", Group: "glm"},
	{ID: "zai-org/GLM-5", Name: "GLM-5", Group: "glm"},

	{ID: "gpt-6-luna", Name: "GPT-6 Luna", Group: "openai"},
	{ID: "gpt-5.6-luna", Name: "GPT-5.6 Luna", Group: "openai"},

	{ID: "xai/grok-4.5", Name: "Grok 4.5", Group: "grok"},
	{ID: "xai/grok-4.6", Name: "Grok 4.6", Group: "grok"},
	{ID: "xai/grok-4.7", Name: "Grok 4.7", Group: "grok"},

	{ID: "moonshotai/Kimi-K3", Name: "K3", Group: "kimi"},
	{ID: "moonshotai/Kimi-K2.7-Code", Name: "K2.7 Code", Group: "kimi"},
	{ID: "moonshotai/Kimi-K2.7-Code-Highspeed", Name: "K2.7 Code HighSpeed", Group: "kimi"},
	{ID: "moonshotai/Kimi-K2.6", Name: "K2.6", Group: "kimi"},
	{ID: "moonshotai/Kimi-K2.5", Name: "K2.5", Group: "kimi"},

	{ID: "MiniMaxAI/MiniMax-M3", Name: "M3", Group: "minimax"},
	{ID: "MiniMaxAI/MiniMax-M2.7", Name: "M2.7", Group: "minimax"},
	{ID: "MiniMaxAI/MiniMax-M2.5", Name: "M2.5", Group: "minimax"},

	{ID: "xiaomi/mimo-v2.6-flash", Name: "V2.6 Flash", Group: "xiaomi"},
	{ID: "xiaomi/mimo-v2.6-pro", Name: "V2.6 Pro", Group: "xiaomi"},
	{ID: "xiaomi/mimo-v2.5", Name: "V2.5", Group: "xiaomi"},
	{ID: "xiaomi/mimo-v2.5-pro", Name: "V2.5 Pro", Group: "xiaomi"},

	{ID: "tencent/hy3-paid", Name: "Hy3", Group: "tencent"},
	{ID: "tencent/hy4-preview", Name: "Hy4 Preview", Group: "tencent"},

	{ID: "stepfun/Step-5-Preview", Name: "Step 5 Preview", Group: "stepfun"},
	{ID: "stepfun/Step-3.7-Flash", Name: "Step 3.7 Flash", Group: "stepfun"},
	{ID: "stepfun/Step-3.5-Flash", Name: "Step 3.5 Flash", Group: "stepfun"},

	{ID: "mistral/mistral-large-4", Name: "Mistral Large 4", Group: "other"},
	{ID: "meituan/LongCat-2.0", Name: "LongCat 2.0", Group: "other"},
	{ID: "nvidia/nemotron-3-ultra-550b-a55b", Name: "Nemotron 3 Ultra", Group: "other"},
	{ID: "thinkingmachines/inkling", Name: "Inkling", Group: "other"},
	{ID: "thinkingmachines/inkling-small", Name: "Inkling Small", Group: "other"},
	{ID: "meta/muse-spark-1.2-contributor", Name: "Muse Spark 1.2 Contributor", Group: "other"},
	{ID: "meta/muse-spark-1.3-contributor", Name: "Muse Spark 1.3 Contributor", Group: "other"},

	{ID: "stealth/glyph-cluster:free", Name: "Glyph Cluster", Group: "free", Free: true},
	{ID: "inclusionai/ling-3.1-flash:free", Name: "Ling 3.1 Flash", Group: "free", Free: true},
	{ID: "inclusionai/ling-3.0-flash-sante:free", Name: "Ling 3.0 Flash Sante", Group: "free", Free: true},
	{ID: "poolside/laguna-s-2.1-free", Name: "Laguna S 2.1", Group: "free", Free: true},
}

func All() []Model { return append([]Model(nil), catalog...) }

func Resolve(nameOrID string) (Model, bool) {
	want := strings.TrimSpace(nameOrID)
	if want == "" {
		return Model{}, false
	}
	for _, m := range catalog {
		if m.ID == want || strings.EqualFold(m.Name, want) || strings.EqualFold(m.Group+" "+m.Name, want) {
			return m, true
		}
	}
	norm := normalize(want)
	for _, m := range catalog {
		if norm == normalize(m.ID) || norm == normalize(m.Name) || norm == normalize(m.Group+" "+m.Name) {
			return m, true
		}
	}
	return Model{}, false
}

func normalize(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

type Entry struct {
	Model
	Status Status
	Note   string
}

func Entries(live map[string]bool) []Entry {
	out := make([]Entry, 0, len(catalog))
	for _, m := range catalog {
		e := Entry{Model: m, Status: StatusNotTested, Note: "availability not checked; tool-call not verified"}
		if live != nil {
			if live[m.ID] {
				e.Status = StatusVerified
				e.Note = "listed in /models (availability only; tool-call not verified)"
			} else {
				e.Status = StatusUnavailable
				e.Note = "not in the live /models catalog"
			}
		}
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Group != out[j].Group {
			return out[i].Group < out[j].Group
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func FetchIDs(ctx context.Context, baseURL, apiKey string) ([]string, error) {
	if strings.TrimSpace(baseURL) == "" {
		return nil, fmt.Errorf("base URL is empty")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/models", nil)
	if err != nil {
		return nil, err
	}
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("models endpoint returned %d", resp.StatusCode)
	}
	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decode models: %w", err)
	}
	ids := make([]string, 0, len(parsed.Data))
	for _, d := range parsed.Data {
		if d.ID != "" {
			ids = append(ids, d.ID)
		}
	}
	return ids, nil
}

func FetchIDsForModel(ctx context.Context, baseURL, apiKey, modelID string) ([]string, error) {
	modelID = strings.ToLower(strings.TrimSpace(modelID))
	switch {
	case strings.HasPrefix(modelID, "claude"):
		return fetchNativeIDs(ctx, baseURL, "/v1/models", apiKey, "anthropic")
	case strings.HasPrefix(modelID, "gemini"):
		return fetchNativeIDs(ctx, baseURL, "/v1beta/models", apiKey, "gemini")
	default:
		return FetchIDs(ctx, baseURL, apiKey)
	}
}

func fetchNativeIDs(ctx context.Context, baseURL, path, apiKey, protocol string) ([]string, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, fmt.Errorf("base URL is empty")
	}
	endpoint := baseURL + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	switch protocol {
	case "anthropic":
		req.Header.Set("x-api-key", apiKey)
		req.Header.Set("anthropic-version", "2023-06-01")
	case "gemini":
		req.Header.Set("x-goog-api-key", apiKey)
	}
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("models endpoint returned %d", resp.StatusCode)
	}
	switch protocol {
	case "anthropic":
		var parsed struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &parsed); err != nil {
			return nil, fmt.Errorf("decode models: %w", err)
		}
		ids := make([]string, 0, len(parsed.Data))
		for _, item := range parsed.Data {
			if item.ID != "" {
				ids = append(ids, item.ID)
			}
		}
		return ids, nil
	case "gemini":
		var parsed struct {
			Models []struct {
				Name                       string   `json:"name"`
				SupportedGenerationMethods []string `json:"supportedGenerationMethods"`
			} `json:"models"`
		}
		if err := json.Unmarshal(body, &parsed); err != nil {
			return nil, fmt.Errorf("decode models: %w", err)
		}
		ids := make([]string, 0, len(parsed.Models))
		for _, item := range parsed.Models {
			if !contains(item.SupportedGenerationMethods, "generateContent") {
				continue
			}
			id := strings.TrimPrefix(item.Name, "models/")
			if id != "" {
				ids = append(ids, id)
			}
		}
		return ids, nil
	default:
		return nil, fmt.Errorf("unsupported model-list protocol %q", protocol)
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
