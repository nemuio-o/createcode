package i18n

import (
	"testing"
)

func clearEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"CREATECODE_LANG", "LC_ALL", "LANG"} {
		t.Setenv(key, "")
	}
}

func TestResolveOrder(t *testing.T) {
	tests := []struct {
		name string
		flag string
		env  map[string]string
		want string
	}{
		{name: "default", want: "en"},
		{name: "flag wins", flag: "ja", env: map[string]string{"CREATECODE_LANG": "en", "LANG": "en_US.UTF-8"}, want: "ja"},
		{name: "createcode lang", env: map[string]string{"CREATECODE_LANG": "ja_JP.UTF-8", "LC_ALL": "en_US.UTF-8"}, want: "ja"},
		{name: "lc all beats lang", env: map[string]string{"LC_ALL": "ja_JP.UTF-8", "LANG": "en_US.UTF-8"}, want: "ja"},
		{name: "lang", env: map[string]string{"LANG": "ja_JP.UTF-8"}, want: "ja"},
		{name: "unknown falls back to english", env: map[string]string{"LANG": "fr_FR.UTF-8"}, want: "en"},
		{name: "unknown flag falls back to english", flag: "de", env: map[string]string{"LANG": "ja_JP.UTF-8"}, want: "en"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearEnv(t)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			if got := Resolve(tt.flag); got != tt.want {
				t.Fatalf("Resolve(%q) = %q, want %q", tt.flag, got, tt.want)
			}
		})
	}
}

func TestNormalize(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"ja", "ja"},
		{"ja_JP.UTF-8", "ja"},
		{"JA", "ja"},
		{" en ", "en"},
		{"en_US.UTF-8", "en"},
		{"", "en"},
		{"fr", "en"},
	} {
		if got := Normalize(tc.in); got != tc.want {
			t.Fatalf("Normalize(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestUnknownKeyReturnsKey(t *testing.T) {
	for _, lang := range Languages() {
		if got := T(lang, "does.not.exist", "x", "y"); got != "does.not.exist" {
			t.Fatalf("T(%q, unknown) = %q, want the key", lang, got)
		}
	}
}

func TestPlaceholders(t *testing.T) {
	clearEnv(t)
	got := T("en", "doctor.config.ok", "model", "gpt-4")
	if got != "config:   ok (model=gpt-4)" {
		t.Fatalf("pairs = %q", got)
	}
	got = T("ja", "doctor.config.fail", map[string]any{"error": "boom"})
	if got != "設定:     FAIL - boom" {
		t.Fatalf("map = %q", got)
	}
	got = T("en", "doctor.database.fail", "error", nil)
	if got != "database: FAIL - <nil>" {
		t.Fatalf("nil value = %q", got)
	}
	// Unknown placeholders stay intact instead of being dropped.
	got = T("en", "doctor.config.fail", "other", "x")
	if got != "config:   FAIL - {error}" {
		t.Fatalf("unfilled placeholder = %q", got)
	}
}

func TestCatalogKeyParity(t *testing.T) {
	en := Keys("en")
	for _, lang := range Languages() {
		keys := Keys(lang)
		if len(keys) != len(en) {
			t.Fatalf("%s has %d keys, en has %d", lang, len(keys), len(en))
		}
		for i := range keys {
			if keys[i] != en[i] {
				t.Fatalf("%s key %q differs from en key %q", lang, keys[i], en[i])
			}
		}
	}
}
