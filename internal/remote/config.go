// Package remote runs commands and copies files on configured SSH hosts.
//
// It deliberately shells out to the system ssh/scp binaries instead of adding
// a Go SSH dependency. Only aliases declared in the SSH config are accepted, so
// a model cannot ask for an arbitrary destination.
package remote

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ErrUnknownHost is returned when an alias is absent from the config.
var ErrUnknownHost = errors.New("unknown ssh host")

const maxConfigBytes = 1 << 20

// Host is one configured SSH destination. Host is the optional real
// destination (hostname or IP); when empty the alias itself is used.
type Host struct {
	Host     string `json:"host"`
	User     string `json:"user"`
	Port     int    `json:"port"`
	Identity string `json:"identity"`
	Workdir  string `json:"workdir"`
}

// Config is the ~/.createcode/ssh.json document.
type Config struct {
	Hosts map[string]Host `json:"hosts"`
}

// ConfigPath returns CREATECODE_SSH_CONFIG when set, otherwise
// ~/.createcode/ssh.json.
func ConfigPath() string {
	if p := strings.TrimSpace(os.Getenv("CREATECODE_SSH_CONFIG")); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".createcode", "ssh.json")
}

// LoadConfig reads the SSH config. A missing file is an error because remote
// execution cannot be safely guessed; permissions are checked on non-Windows
// hosts so another local user cannot rewrite destinations.
func LoadConfig(path string) (*Config, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("cannot locate the SSH config")
	}
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("SSH config not found: %s", path)
		}
		return nil, fmt.Errorf("cannot read SSH config: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("SSH config is not a regular file: %s", path)
	}
	if info.Size() > maxConfigBytes {
		return nil, fmt.Errorf("SSH config is too large: %s", path)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("SSH config %s must not be accessible by group or other (chmod 600)", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read SSH config: %w", err)
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("SSH config is not valid JSON: %w", err)
	}
	return &cfg, nil
}

// Lookup returns a validated host by alias. Aliases are exact and must not look
// like command-line options; the alias is also the only destination accepted
// unless the config supplies an explicit host field.
func (c *Config) Lookup(alias string) (Host, error) {
	if c == nil || alias == "" {
		return Host{}, unknownHost(alias)
	}
	h, ok := c.Hosts[alias]
	if !ok {
		return Host{}, unknownHost(alias)
	}
	if err := validateAlias(alias); err != nil {
		return Host{}, err
	}
	if err := h.validate(alias); err != nil {
		return Host{}, fmt.Errorf("ssh host %q: %w", alias, err)
	}
	return h, nil
}

func unknownHost(alias string) error {
	return fmt.Errorf("%w %q", ErrUnknownHost, alias)
}

func validateAlias(alias string) error {
	if strings.HasPrefix(alias, "-") {
		return fmt.Errorf("ssh host alias %q must not start with '-'", alias)
	}
	if strings.IndexFunc(alias, func(r rune) bool {
		return r <= ' ' || r == 0x7f
	}) >= 0 {
		return fmt.Errorf("ssh host alias %q must not contain whitespace or control characters", alias)
	}
	return nil
}

func (h Host) validate(alias string) error {
	dest := h.destination(alias)
	if dest == "" || strings.HasPrefix(dest, "-") {
		return errors.New("destination must not be empty or start with '-'")
	}
	if host := strings.TrimSpace(h.Host); host != "" && strings.HasPrefix(host, "-") {
		return errors.New("host must not start with '-'")
	}
	if strings.IndexFunc(dest, func(r rune) bool {
		return r <= ' ' || r == 0x7f
	}) >= 0 {
		return errors.New("destination must not contain whitespace or control characters")
	}
	if h.User != "" {
		if strings.ContainsAny(h.User, "@:") || strings.IndexFunc(h.User, func(r rune) bool {
			return r <= ' ' || r == 0x7f
		}) >= 0 {
			return fmt.Errorf("user %q is not a valid SSH user", h.User)
		}
	}
	if h.Port < 0 || h.Port > 65535 {
		return fmt.Errorf("port %d is out of range", h.Port)
	}
	if strings.ContainsRune(h.Identity, 0) {
		return errors.New("identity path contains a NUL byte")
	}
	if strings.ContainsRune(h.Workdir, 0) {
		return errors.New("workdir contains a NUL byte")
	}
	return nil
}

func (h Host) destination(alias string) string {
	host := strings.TrimSpace(h.Host)
	if host == "" {
		host = alias
	}
	if h.User != "" {
		return h.User + "@" + host
	}
	return host
}
