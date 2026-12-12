package pricing

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writePricingFile(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pricing.json")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadAndEstimate(t *testing.T) {
	path := writePricingFile(t, `{"provider/model":{"input":0.15,"output":0.60}}`)
	table, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cost := table.Estimate("provider/model", 1_000_000, 500_000)
	if cost == nil {
		t.Fatal("cost = nil, want an estimate")
	}
	if got, want := *cost, 0.45; got < want-1e-9 || got > want+1e-9 {
		t.Fatalf("cost = %v, want %v", got, want)
	}
	if got := table.Estimate("provider/other", 1, 1); got != nil {
		t.Fatalf("undefined model cost = %v, want nil", *got)
	}
	if models := table.Models(); len(models) != 1 || models[0] != "provider/model" {
		t.Fatalf("models = %v", models)
	}
}

func TestLoadMissingFileIsEmpty(t *testing.T) {
	table, err := Load(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(table) != 0 {
		t.Fatalf("table = %+v, want empty", table)
	}
}

func TestLoadRejectsBrokenPricing(t *testing.T) {
	cases := map[string]string{
		"invalid json":  `{"provider/model":`,
		"not object":    `[]`,
		"null model":    `{"provider/model":null}`,
		"missing input": `{"provider/model":{"output":1}}`,
		"not number":    `{"provider/model":{"input":"x","output":1}}`,
		"negative":      `{"provider/model":{"input":-1,"output":1}}`,
		"trailing data": `{"provider/model":{"input":1,"output":1}} {}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(writePricingFile(t, body)); err == nil {
				t.Fatalf("Load(%q) = nil error", body)
			}
		})
	}
}

func TestDefaultPathHonoursOverride(t *testing.T) {
	want := filepath.Join(t.TempDir(), "custom.json")
	t.Setenv("CREATECODE_PRICING", want)
	got, err := DefaultPath()
	if err != nil || got != want {
		t.Fatalf("DefaultPath = %q, %v; want %q", got, err, want)
	}
}

func TestLoadDefaultSource(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	home := os.Getenv("HOME")
	path := filepath.Join(home, ".createcode", "pricing.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"m":{"input":1,"output":2}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	table, source, err := LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	if len(table) != 1 || source != path {
		t.Fatalf("table=%v source=%q, want source %q", table, source, path)
	}
}

func TestLoadDefaultMissingSource(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CREATECODE_PRICING", "")
	table, source, err := LoadDefault()
	if err != nil || len(table) != 0 || source != "" {
		t.Fatalf("table=%v source=%q err=%v, want empty source", table, source, err)
	}
	if !strings.Contains(filepath.Join(home, ".createcode", "pricing.json"), "pricing.json") {
		t.Fatal("unreachable")
	}
}

func TestLoadDefaultBrokenKeepsSource(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CREATECODE_PRICING", "")
	path := filepath.Join(home, ".createcode", "pricing.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	table, source, err := LoadDefault()
	if err == nil || len(table) != 0 || source != path {
		t.Fatalf("table=%v source=%q err=%v, want error with source", table, source, err)
	}
}
