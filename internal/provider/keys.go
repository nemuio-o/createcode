package provider

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/nemuio-o/createcode/internal/config"
)

// keyRing is the shared, bounded rotation state for one provider pool. Each key
// is attempted at most once per request, so a pool can never loop forever.
type keyRing struct {
	mu       sync.Mutex
	provider string
	keys     []string
	idx      int
}

func newKeyRing(provider string, keys []string) keyRing {
	if provider == "" {
		provider = config.DefaultSecretName
	}
	return keyRing{provider: provider, keys: normalizeKeys(keys)}
}

func (r *keyRing) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.keys)
}

func (r *keyRing) current() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.keys) == 0 {
		return ""
	}
	return r.keys[r.idx%len(r.keys)]
}

// rotate records the failed key in the key audit log and advances the ring.
func (r *keyRing) rotate(reason int) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.keys) < 2 {
		return false
	}
	failed := r.idx % len(r.keys)
	_ = config.AppendKeyAudit(r.provider, failed+1, strconv.Itoa(reason))
	r.idx = (failed + 1) % len(r.keys)
	return true
}

func normalizeKeys(keys []string) []string {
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

// envKeys returns CREATECODE_API_KEYS followed by the explicit key, preserving
// the pre-existing environment-list behavior while keeping the value itself out
// of any persisted store.
func envKeys(apiKey string) []string {
	keys := splitKeys(os.Getenv("CREATECODE_API_KEYS"))
	if apiKey = strings.TrimSpace(apiKey); apiKey != "" {
		keys = append(keys, apiKey)
	}
	return normalizeKeys(keys)
}

func keyError(err error, tried int) error {
	if err == nil {
		err = fmt.Errorf("provider request failed")
	}
	return fmt.Errorf("%w (tried %d keys)", err, tried)
}

func providerNameForBaseURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return config.DefaultSecretName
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
		return config.DefaultSecretName
	}
}
