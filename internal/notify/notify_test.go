package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestSlack(t *testing.T) {
	var gotBody, gotCT string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		gotCT = r.Header.Get("Content-Type")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	if err := Slack(context.Background(), srv.URL, "deploy done"); err != nil {
		t.Fatalf("Slack: %v", err)
	}
	if gotCT != "application/json" {
		t.Fatalf("content-type = %q", gotCT)
	}
	var payload map[string]string
	if err := json.Unmarshal([]byte(gotBody), &payload); err != nil || payload["text"] != "deploy done" {
		t.Fatalf("body = %q, err = %v", gotBody, err)
	}

	if err := Slack(context.Background(), srv.URL, ""); err == nil {
		t.Fatalf("empty text: err = nil, want error")
	}
	if err := Slack(context.Background(), "ftp://example.com", "x"); err == nil {
		t.Fatalf("non-http webhook: err = nil, want error")
	}
	if err := Slack(context.Background(), "http://", "x"); err == nil {
		t.Fatalf("hostless webhook: err = nil, want error")
	}
}

func TestSlackErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("boom"))
	}))
	defer srv.Close()
	err := Slack(context.Background(), srv.URL, "x")
	if err == nil {
		t.Fatalf("err = nil, want error")
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	if got := Load(dir); got.Webhook != "" {
		t.Fatalf("missing = %+v, want empty", got)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "notify.json"), []byte(`{"webhook":"https://hooks.example.com/x"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Load(dir); got.Webhook != "https://hooks.example.com/x" {
		t.Fatalf("loaded = %+v", got)
	}
}

func TestWebhookSettingsUseCurrentUserSecretStore(t *testing.T) {
	secrets := filepath.Join(t.TempDir(), "secrets.json")
	t.Setenv("CREATECODE_SECRETS", secrets)
	t.Setenv("CREATECODE_NOTIFY_WEBHOOK", "")
	root := t.TempDir()
	webhook := "https://hooks.example.test/services/synthetic-token"

	if err := SetWebhook(webhook); err != nil {
		t.Fatal(err)
	}
	if got := Load(root).Webhook; got != webhook {
		t.Fatalf("Load webhook = %q", got)
	}
	configured, source, err := WebhookStatus()
	if err != nil || !configured || source != "secret-store" {
		t.Fatalf("WebhookStatus = %v, %q, %v", configured, source, err)
	}

	if err := os.MkdirAll(filepath.Join(root, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	projectOverride := `{"webhook":"https://hooks.example.test/project-override"}`
	if err := os.WriteFile(filepath.Join(root, ".createcode", "notify.json"), []byte(projectOverride), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := Load(root).Webhook; got != "https://hooks.example.test/project-override" {
		t.Fatalf("workspace override = %q", got)
	}

	if err := SetWebhook("http://hooks.example.test/insecure"); err == nil {
		t.Fatal("insecure webhook URL accepted")
	}
	t.Setenv("CREATECODE_NOTIFY_WEBHOOK", "https://hooks.example.test/from-env")
	if err := SetWebhook(webhook); err == nil {
		t.Fatal("setting replaced environment-managed webhook")
	}
	configured, source, err = WebhookStatus()
	if err != nil || !configured || source != "environment" {
		t.Fatalf("environment WebhookStatus = %v, %q, %v", configured, source, err)
	}
	t.Setenv("CREATECODE_NOTIFY_WEBHOOK", "")

	if err := ClearWebhook(); err != nil {
		t.Fatal(err)
	}
	configured, source, err = WebhookStatus()
	if err != nil || configured || source != "none" {
		t.Fatalf("cleared WebhookStatus = %v, %q, %v", configured, source, err)
	}
}
