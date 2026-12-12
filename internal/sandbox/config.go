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

const DefaultProfileName = "default"

type Config struct {
	Default  string             `json:"default"`
	Profiles map[string]Profile `json:"profiles"`

	AutoAllowDomains []string `json:"auto_allow_domains,omitempty"`
}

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

func DefaultConfig() Config {
	return Config{
		Default: DefaultProfileName,
		Profiles: map[string]Profile{
			DefaultProfileName: {Name: DefaultProfileName, KillOnClose: true},
		},
	}
}

func Load() (Config, error) {
	path, err := DefaultPath()
	if err != nil {
		return Config{}, err
	}
	return LoadFile(path)
}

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

func (c Config) Names() []string {
	names := make([]string, 0, len(c.Profiles))
	for name := range c.Profiles {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (c Config) SortedProfiles() []Profile {
	names := c.Names()
	out := make([]Profile, 0, len(names))
	for _, name := range names {
		out = append(out, c.Profiles[name])
	}
	return out
}
