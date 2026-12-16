package model

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/config"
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
	if want == "" || strings.Contains(want, "::") {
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

type Listed struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	ContextWindow int    `json:"contextWindow,omitempty"`
	Vision        bool   `json:"vision"`
	VisionKnown   bool   `json:"visionKnown"`
	Free          bool   `json:"free"`
}

func FetchModels(ctx context.Context, baseURL, apiKey, modelID string) ([]Listed, error) {
	protocol := config.ProtocolForBaseURL(baseURL)
	if protocol == "" {
		modelID = strings.ToLower(strings.TrimSpace(modelID))
		switch {
		case strings.HasPrefix(modelID, "claude"):
			protocol = "anthropic"
		case strings.HasPrefix(modelID, "gemini"):
			protocol = "gemini"
		default:
			protocol = "openai"
		}
	}
	switch protocol {
	case "anthropic":
		return fetchAnthropicModels(ctx, baseURL, apiKey)
	case "gemini":
		return fetchGeminiModels(ctx, baseURL, apiKey)
	default:
		return fetchOpenAIModels(ctx, baseURL, apiKey)
	}
}

func FetchIDs(ctx context.Context, baseURL, apiKey string) ([]string, error) {
	models, err := FetchModels(ctx, baseURL, apiKey, "")
	return listedIDs(models), err
}

func FetchIDsForModel(ctx context.Context, baseURL, apiKey, modelID string) ([]string, error) {
	models, err := FetchModels(ctx, baseURL, apiKey, modelID)
	return listedIDs(models), err
}

func listedIDs(models []Listed) []string {
	ids := make([]string, 0, len(models))
	for _, m := range models {
		if m.ID != "" {
			ids = append(ids, m.ID)
		}
	}
	return ids
}

func fetchOpenAIModels(ctx context.Context, baseURL, apiKey string) ([]Listed, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, fmt.Errorf("base URL is empty")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/models", nil)
	if err != nil {
		return nil, err
	}
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	body, err := doModelList(req)
	if err != nil {
		return nil, err
	}
	items, err := decodeModelListItems(body)
	if err != nil {
		return nil, fmt.Errorf("decode models: %w", err)
	}
	out := make([]Listed, 0, len(items))
	for _, item := range items {
		if entry, ok := parseOpenAIListed(item); ok {
			out = append(out, entry)
		}
	}
	return out, nil
}

func fetchAnthropicModels(ctx context.Context, baseURL, apiKey string) ([]Listed, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, fmt.Errorf("base URL is empty")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/v1/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("x-api-key", apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")
	body, err := doModelList(req)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decode models: %w", err)
	}
	if len(parsed.Data) == 0 || string(parsed.Data) == "null" {
		return []Listed{}, nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(parsed.Data, &items); err != nil {
		return nil, fmt.Errorf("decode models: %w", err)
	}
	out := make([]Listed, 0, len(items))
	for _, item := range items {
		var fields map[string]json.RawMessage
		if json.Unmarshal(item, &fields) != nil {
			continue
		}
		id := rawString(fields["id"])
		if id == "" {
			continue
		}
		name := rawString(fields["display_name"])
		if name == "" {
			name = id
		}
		out = append(out, Listed{
			ID:            id,
			Name:          name,
			ContextWindow: rawInt(fields["max_input_tokens"]),
			Vision:        true,
			VisionKnown:   true,
		})
	}
	return out, nil
}

func fetchGeminiModels(ctx context.Context, baseURL, apiKey string) ([]Listed, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, fmt.Errorf("base URL is empty")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/v1beta/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("x-goog-api-key", apiKey)
	body, err := doModelList(req)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Models json.RawMessage `json:"models"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decode models: %w", err)
	}
	if len(parsed.Models) == 0 || string(parsed.Models) == "null" {
		return []Listed{}, nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(parsed.Models, &items); err != nil {
		return nil, fmt.Errorf("decode models: %w", err)
	}
	out := make([]Listed, 0, len(items))
	for _, item := range items {
		var fields map[string]json.RawMessage
		if json.Unmarshal(item, &fields) != nil {
			continue
		}
		id := strings.TrimPrefix(rawString(fields["name"]), "models/")
		if id == "" {
			continue
		}
		methods, _ := rawStringSlice(fields["supportedGenerationMethods"])
		if !contains(methods, "generateContent") {
			continue
		}
		name := rawString(fields["displayName"])
		if name == "" {
			name = id
		}
		out = append(out, Listed{
			ID:            id,
			Name:          name,
			ContextWindow: rawInt(fields["inputTokenLimit"]),
			Vision:        true,
			VisionKnown:   true,
		})
	}
	return out, nil
}

func doModelList(req *http.Request) ([]byte, error) {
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
	return body, nil
}

func decodeModelListItems(body []byte) ([]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var items []json.RawMessage
		if err := json.Unmarshal(trimmed, &items); err != nil {
			return nil, err
		}
		return items, nil
	}
	var parsed struct {
		Data   json.RawMessage `json:"data"`
		Models json.RawMessage `json:"models"`
	}
	if err := json.Unmarshal(trimmed, &parsed); err != nil {
		return nil, err
	}
	raw := parsed.Data
	if len(raw) == 0 || string(raw) == "null" {
		raw = parsed.Models
	}
	if len(raw) == 0 || string(raw) == "null" {
		return []json.RawMessage{}, nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	return items, nil
}

var nonChatModelTypes = map[string]bool{
	"image": true, "video": true, "embedding": true, "rerank": true,
	"audio": true, "speech": true, "transcription": true, "moderation": true,
}

func parseOpenAIListed(raw json.RawMessage) (Listed, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return Listed{}, false
	}
	id := rawString(fields["id"])
	if id == "" {
		return Listed{}, false
	}
	if typ := strings.ToLower(strings.TrimSpace(rawString(fields["type"]))); nonChatModelTypes[typ] {
		return Listed{}, false
	}
	name := rawString(fields["name"])
	if name == "" {
		name = id
	}
	contextWindow := firstPositive(
		rawInt(fields["context_length"]),
		rawInt(fields["context_window"]),
		rawInt(fields["max_context_length"]),
		rawInt(fields["max_model_len"]),
		metadataContextWindow(fields["metadata"]),
	)
	vision, visionKnown := entryVision(fields)
	return Listed{
		ID:            id,
		Name:          name,
		ContextWindow: contextWindow,
		Vision:        vision,
		VisionKnown:   visionKnown,
		Free:          entryFree(id, fields),
	}, true
}

func firstPositive(values ...int) int {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}

func metadataContextWindow(raw json.RawMessage) int {
	var metadata map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &metadata) != nil {
		return 0
	}
	return rawInt(metadata["context_length"])
}

func entryVision(fields map[string]json.RawMessage) (bool, bool) {
	vision, known := false, false
	if architecture := rawObject(fields["architecture"]); architecture != nil {
		if modalities, ok := rawStringSlice(architecture["input_modalities"]); ok {
			known = true
			if containsVisionWord(modalities) {
				vision = true
			}
		}
	}
	if modalities := rawObject(fields["modalities"]); modalities != nil {
		if input, ok := rawStringSlice(modalities["input"]); ok {
			known = true
			if containsVisionWord(input) {
				vision = true
			}
		}
	}
	if capabilities := rawObject(fields["capabilities"]); capabilities != nil {
		if flag, ok := rawBool(capabilities["vision"]); ok {
			known = true
			if flag {
				vision = true
			}
		}
	}
	for _, tags := range [][]string{
		mustStringSlice(fields["tags"]),
		mustStringSlice(rawObjectField(fields["metadata"], "tags")),
	} {
		for _, tag := range tags {
			lower := strings.ToLower(strings.TrimSpace(tag))
			if strings.Contains(lower, "vision") || strings.Contains(lower, "vlm") {
				vision = true
				known = true
			}
		}
	}
	return vision, known
}

func entryFree(id string, fields map[string]json.RawMessage) bool {
	if strings.HasSuffix(strings.ToLower(id), ":free") {
		return true
	}
	pricing := rawObject(fields["pricing"])
	if pricing == nil {
		return false
	}
	prompt := rawScalarString(pricing["prompt"])
	completion := rawScalarString(pricing["completion"])
	return prompt != "" && completion != "" && prompt == "0" && completion == "0"
}

func rawString(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '"' {
		return ""
	}
	var out string
	if json.Unmarshal(raw, &out) != nil {
		return ""
	}
	return out
}

func rawScalarString(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	if raw[0] == '"' {
		return strings.TrimSpace(rawString(raw))
	}
	return strings.TrimSpace(string(raw))
}

func rawInt(raw json.RawMessage) int {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return 0
	}
	if raw[0] == '"' {
		value := strings.TrimSpace(rawString(raw))
		if n, err := strconv.Atoi(value); err == nil {
			return n
		}
		if f, err := strconv.ParseFloat(value, 64); err == nil {
			return int(f)
		}
		return 0
	}
	if n, err := strconv.Atoi(string(raw)); err == nil {
		return n
	}
	if f, err := strconv.ParseFloat(string(raw), 64); err == nil {
		return int(f)
	}
	return 0
}

func rawBool(raw json.RawMessage) (bool, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return false, false
	}
	var value bool
	if json.Unmarshal(raw, &value) == nil {
		return value, true
	}
	return false, false
}

func rawObject(raw json.RawMessage) map[string]json.RawMessage {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '{' {
		return nil
	}
	var out map[string]json.RawMessage
	if json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}

func rawObjectField(raw json.RawMessage, key string) json.RawMessage {
	obj := rawObject(raw)
	if obj == nil {
		return nil
	}
	return obj[key]
}

func rawStringSlice(raw json.RawMessage) ([]string, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '[' {
		return nil, false
	}
	var values []json.RawMessage
	if json.Unmarshal(raw, &values) != nil {
		return nil, false
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if s := rawString(value); s != "" {
			out = append(out, s)
		}
	}
	return out, true
}

func mustStringSlice(raw json.RawMessage) []string {
	values, _ := rawStringSlice(raw)
	return values
}

func containsVisionWord(values []string) bool {
	for _, value := range values {
		lower := strings.ToLower(strings.TrimSpace(value))
		if strings.Contains(lower, "image") || strings.Contains(lower, "vision") || strings.Contains(lower, "vlm") {
			return true
		}
	}
	return false
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
