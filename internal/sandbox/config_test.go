package sandbox

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadFileProfiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sandbox.json")
	data := `{
  "default": "safe",
  "profiles": {
    "safe": {
      "name": "safe",
      "allow_write_dirs": ["work"],
      "inspect_dirs": ["work", "src"],
      "deny_read_dirs": ["secrets"],
      "env_allowlist": ["HOME"],
      "max_memory_mb": 128,
      "max_cpu_percent": 50,
      "kill_on_close": true,
      "timeout_sec": 5
    },
    "default": {}
  }
}`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if cfg.Default != "safe" {
		t.Fatalf("default = %q, want safe", cfg.Default)
	}
	p := cfg.Profiles["safe"]
	if p.Name != "safe" || p.MaxMemoryMB != 128 || p.MaxCPUPercent != 50 || !p.KillOnClose || p.TimeoutSec != 5 {
		t.Fatalf("unexpected profile: %+v", p)
	}
	if len(p.AllowWriteDirs) != 1 || p.AllowWriteDirs[0] != "work" {
		t.Fatalf("allow write dirs = %v", p.AllowWriteDirs)
	}
	if len(p.InspectDirs) != 2 || p.InspectDirs[0] != "work" || p.InspectDirs[1] != "src" {
		t.Fatalf("inspect dirs = %v", p.InspectDirs)
	}
	if len(p.EnvAllowlist) != 1 || p.EnvAllowlist[0] != "HOME" {
		t.Fatalf("env allowlist = %v", p.EnvAllowlist)
	}
	if got := cfg.Names(); len(got) != 2 || got[0] != "default" || got[1] != "safe" {
		t.Fatalf("names = %v", got)
	}
}

func TestLoadFileAppContainerProfile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sandbox.json")
	data := `{"default":"strict","profiles":{"strict":{"require_app_container":true,"allow_read_dirs":["C:\\Program Files\\Git\\cmd"],"allow_write_dirs":["work"],"deny_read_dirs":["secrets"]}}}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	profile := cfg.Profiles["strict"]
	if !profile.RequireAppContainer || len(profile.AllowReadDirs) != 1 || len(profile.AllowWriteDirs) != 1 || len(profile.DenyReadDirs) != 1 {
		t.Fatalf("AppContainer profile fields were not loaded: %+v", profile)
	}
}

func TestProfileRejectsAllowReadDirsWithoutAppContainer(t *testing.T) {
	if err := (Profile{AllowReadDirs: []string{"tools"}}).Validate(); err == nil {
		t.Fatal("AllowReadDirs without RequireAppContainer must not be silently ignored")
	}
}

func TestLoadFileAutoAllowDomains(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sandbox.json")
	data := `{"default":"default","profiles":{"default":{}},"auto_allow_domains":[" go.dev ","example.com"]}`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if len(cfg.AutoAllowDomains) != 2 || cfg.AutoAllowDomains[0] != "go.dev" || cfg.AutoAllowDomains[1] != "example.com" {
		t.Fatalf("auto_allow_domains = %v", cfg.AutoAllowDomains)
	}
	for _, entry := range []string{"*.go.dev", "go.dev/api", "go.dev:443", "go dev"} {
		data := `{"default":"default","profiles":{"default":{}},"auto_allow_domains":["` + entry + `"]}`
		bad := filepath.Join(t.TempDir(), "sandbox.json")
		if err := os.WriteFile(bad, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadFile(bad); err == nil {
			t.Errorf("auto_allow_domains entry %q was accepted", entry)
		}
	}
}

func TestLoadFileMissingReturnsDefault(t *testing.T) {
	cfg, err := LoadFile(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if cfg.Default != DefaultProfileName {
		t.Fatalf("default = %q", cfg.Default)
	}
	if _, ok := cfg.Profiles[DefaultProfileName]; !ok {
		t.Fatalf("missing built-in default profile: %+v", cfg.Profiles)
	}
}

func TestLoadFileRejectsInvalidConfig(t *testing.T) {
	cases := map[string]string{
		"unknown field":   `{"default":"default","profiles":{"default":{"bogus":1}}}`,
		"missing default": `{"default":"nope","profiles":{"default":{}}}`,
		"negative memory": `{"default":"default","profiles":{"default":{"max_memory_mb":-1}}}`,
		"bad cpu":         `{"default":"default","profiles":{"default":{"max_cpu_percent":101}}}`,
		"mismatched name": `{"default":"default","profiles":{"default":{"name":"other"}}}`,
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "sandbox.json")
			if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadFile(path); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}
