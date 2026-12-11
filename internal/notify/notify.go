// Package notify posts messages to a chat webhook (Slack-compatible incoming
// webhook: POST JSON {"text": ...}).
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/config"
)

// Config is the parsed .createcode/notify.json.
type Config struct {
	Webhook string `json:"webhook"`
}

// Load reads <root>/.createcode/notify.json (missing/invalid => empty).
func Load(root string) Config {
	data, err := os.ReadFile(filepath.Join(root, ".createcode", "notify.json"))
	if err == nil {
		var cfg Config
		if json.Unmarshal(data, &cfg) == nil && strings.TrimSpace(cfg.Webhook) != "" {
			return cfg
		}
	}
	if value := strings.TrimSpace(os.Getenv("CREATECODE_NOTIFY_WEBHOOK")); value != "" {
		return Config{Webhook: value}
	}
	value, _ := config.GetSecret(WebhookSecretName)
	return Config{Webhook: strings.TrimSpace(value)}
}

// WebhookSecretName is stored in the current user's protected secret store.
const WebhookSecretName = "createcode_notify_webhook"

// WebhookStatus reports configuration without returning the secret value.
func WebhookStatus() (configured bool, source string, err error) {
	if strings.TrimSpace(os.Getenv("CREATECODE_NOTIFY_WEBHOOK")) != "" {
		return true, "environment", nil
	}
	value, err := config.GetSecret(WebhookSecretName)
	if err != nil {
		return false, "", err
	}
	if strings.TrimSpace(value) != "" {
		return true, "secret-store", nil
	}
	return false, "none", nil
}

// SetWebhook validates an HTTPS endpoint before saving it to the current
// user's protected secret store. A workspace notify.json remains an override.
func SetWebhook(value string) error {
	value = strings.TrimSpace(value)
	if len(value) > 2048 {
		return fmt.Errorf("webhook URL is too long")
	}
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("webhook URL must be an HTTPS URL without user information or a fragment")
	}
	if strings.TrimSpace(os.Getenv("CREATECODE_NOTIFY_WEBHOOK")) != "" {
		return fmt.Errorf("webhook URL is managed by CREATECODE_NOTIFY_WEBHOOK")
	}
	return config.SetSecret(WebhookSecretName, value)
}

// ClearWebhook removes the current-user setting. Environment and workspace
// configuration continue to take precedence when present.
func ClearWebhook() error {
	return config.RemoveSecret(WebhookSecretName)
}

// Slack posts text to a Slack-compatible webhook URL.
func Slack(ctx context.Context, webhook, text string) error {
	u, err := url.Parse(strings.TrimSpace(webhook))
	if err != nil {
		return fmt.Errorf("invalid webhook url: %w", err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("webhook url must be http(s) with a host")
	}
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("message text is empty")
	}
	payload, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("webhook request failed: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("webhook returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}
