package sandbox

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

// DefaultProfileName is used when sandbox.json names no default profile.
const DefaultProfileName = "default"

// Config is the contents of ~/.createcode/sandbox.json.
type Config struct {
	Default  string             `json:"default"`
	Profiles map[string]Profile `json:"profiles"`
	// AutoAllowDomains lists hosts that webfetch may reach without a prompt in
	// sandbox mode. Entries are bare host names: a wildcard, a path or a port
	// is rejected so a repository cannot smuggle in a broader rule.
	AutoAllowDomains []string `json:"auto_allow_domains,omitempty"`
}

// DefaultPath returns the sandbox profile file, honoring
// CREATECODE_SANDBOX_CONFIG for tests and non-standard setups.
func DefaultPath() (string, error) {
	if p := strings.TrimSpace(os.Getenv("CREATECODE_SANDBOX_CONFIG")); p != "" {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".createcode", "sandbox.json"), nil
}

// DefaultConfig returns the built-in configuration used when no file exists.
func DefaultConfig() Config {
	return Config{
		Default: DefaultProfileName,
		Profiles: map[string]Profile{
			DefaultProfileName: {Name: DefaultProfileName, KillOnClose: true},
		},
	}
}

// Load reads the default profile file.
func Load() (Config, error) {
	path, err := DefaultPath()
	if err != nil {
		return Config{}, err
	}
	return LoadFile(path)
}

// LoadFile reads and validates a sandbox profile file. A missing file is not
// an error; it returns DefaultConfig.
func LoadFile(path string) (Config, error) {
	if strings.TrimSpace(path) == "" {
		return Config{}, errors.New("sandbox: empty config path")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return DefaultConfig(), nil
		}
		return Config{}, fmt.Errorf("sandbox: read %s: %w", path, err)
	}
	var cfg Config
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("sandbox: parse %s: %w", path, err)
	}
	if err := cfg.normalize(); err != nil {
		return Config{}, fmt.Errorf("sandbox: %s: %w", path, err)
	}
	return cfg, nil
}

func (c *Config) normalize() error {
	if c.Profiles == nil {
		c.Profiles = make(map[string]Profile)
	}
	domains := make([]string, 0, len(c.AutoAllowDomains))
	for _, entry := range c.AutoAllowDomains {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if strings.ContainsAny(entry, "*/:") || strings.IndexFunc(entry, unicode.IsSpace) >= 0 {
			return fmt.Errorf("auto_allow_domains entry %q must be a bare host name", entry)
		}
		domains = append(domains, entry)
	}
	c.AutoAllowDomains = domains
	c.Default = strings.TrimSpace(c.Default)
	if c.Default == "" {
		c.Default = DefaultProfileName
	}
	if len(c.Profiles) == 0 {
		c.Profiles[DefaultProfileName] = Profile{Name: DefaultProfileName, KillOnClose: true}
	}
	for name, profile := range c.Profiles {
		if strings.TrimSpace(name) == "" {
			return errors.New("profile name must not be empty")
		}
		if name != strings.TrimSpace(name) {
			return fmt.Errorf("profile name %q must not have surrounding whitespace", name)
		}
		if profile.Name != "" && profile.Name != name {
			return fmt.Errorf("profile %q has mismatched name %q", name, profile.Name)
		}
		profile.Name = name
		if err := profile.Validate(); err != nil {
			return err
		}
		c.Profiles[name] = profile
	}
	if _, ok := c.Profiles[c.Default]; !ok {
		return fmt.Errorf("default profile %q is not defined", c.Default)
	}
	return nil
}

// Names returns the profile names in sorted order.
func (c Config) Names() []string {
	names := make([]string, 0, len(c.Profiles))
	for name := range c.Profiles {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// SortedProfiles returns the profiles ordered by name.
func (c Config) SortedProfiles() []Profile {
	names := c.Names()
	out := make([]Profile, 0, len(names))
	for _, name := range names {
		out = append(out, c.Profiles[name])
	}
	return out
}
