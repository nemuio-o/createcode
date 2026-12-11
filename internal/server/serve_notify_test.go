package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func notifyRequest(t *testing.T, s *server, method, body string, admin bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/api/v1/notify/webhook", strings.NewReader(body))
	if admin {
		ctx := context.WithValue(req.Context(), authCtxKey{}, authInfo{subject: "synthetic-admin", scopes: map[string]bool{"read": true, "write": true, "admin": true}})
		req = req.WithContext(ctx)
	} else {
		ctx := context.WithValue(req.Context(), authCtxKey{}, authInfo{subject: "synthetic-reader", scopes: map[string]bool{"read": true}})
		req = req.WithContext(ctx)
	}
	response := httptest.NewRecorder()
	s.handleNotifyWebhookSettings(response, req)
	return response
}

func TestNotifyWebhookSettingsAdminAndSecretRedaction(t *testing.T) {
	t.Setenv("CREATECODE_SECRETS", filepath.Join(t.TempDir(), "secrets.json"))
	t.Setenv("CREATECODE_NOTIFY_WEBHOOK", "")
	s := &server{}
	secret := "https://hooks.example.test/services/synthetic-secret-value"

	denied := notifyRequest(t, s, http.MethodPut, `{"webhookSecret":"`+secret+`"}`, false)
	if denied.Code != http.StatusForbidden {
		t.Fatalf("non-admin PUT status=%d body=%s", denied.Code, denied.Body.String())
	}

	put := notifyRequest(t, s, http.MethodPut, `{"webhookSecret":"`+secret+`"}`, true)
	if put.Code != http.StatusOK || strings.Contains(put.Body.String(), secret) {
		t.Fatalf("PUT status=%d body=%s", put.Code, put.Body.String())
	}
	var status notifyWebhookSettings
	if err := json.Unmarshal(put.Body.Bytes(), &status); err != nil || !status.Configured || status.Source != "secret-store" {
		t.Fatalf("PUT response=%+v err=%v", status, err)
	}

	get := notifyRequest(t, s, http.MethodGet, "", true)
	if get.Code != http.StatusOK || strings.Contains(get.Body.String(), secret) {
		t.Fatalf("GET status=%d body=%s", get.Code, get.Body.String())
	}

	remove := notifyRequest(t, s, http.MethodDelete, "", true)
	if remove.Code != http.StatusOK || strings.Contains(remove.Body.String(), secret) {
		t.Fatalf("DELETE status=%d body=%s", remove.Code, remove.Body.String())
	}
}

func TestNotifyWebhookSecretKeyIsRedactedFromDiagnostics(t *testing.T) {
	secret := "https://hooks.example.test/services/synthetic-secret-value"
	got := redactDiagnosticBody([]byte(`{"webhookSecret":"`+secret+`"}`), "application/json")
	if strings.Contains(got, secret) || !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("diagnostic body = %s", got)
	}
}
