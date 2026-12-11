package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type secretAuditEntry struct {
	Time   string `json:"time"`
	Event  string `json:"event"`
	Name   string `json:"name,omitempty"`
	Detail string `json:"detail,omitempty"`
}

func secretsAuditLogPath() string {
	if p := strings.TrimSpace(os.Getenv("CREATECODE_SECRETS_LOG")); p != "" {
		return p
	}
	secrets := SecretsPath()
	if strings.TrimSpace(secrets) == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(secrets), "audit", "secrets.log")
}

func auditSecret(event, name, detail string) {
	path := secretsAuditLogPath()
	if path == "" {
		return
	}
	line, err := json.Marshal(secretAuditEntry{
		Time:   time.Now().UTC().Format(time.RFC3339Nano),
		Event:  event,
		Name:   name,
		Detail: detail,
	})
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(line, '\n'))
}
