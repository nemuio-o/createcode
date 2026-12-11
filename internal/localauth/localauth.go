// Package localauth manages the per-user bearer token used by the loopback
// CreateCode server, so the CLI and desktop can connect without the operator
// copying a secret around.
package localauth

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// TokenFileEnv overrides where the local token is stored.
const TokenFileEnv = "CREATECODE_SERVE_TOKEN_FILE"

// Path returns ~/.createcode/serve-token.
func Path() (string, error) {
	if p := strings.TrimSpace(os.Getenv(TokenFileEnv)); p != "" {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".createcode", "serve-token"), nil
}

// Load reads the stored token. A missing file returns "".
func Load() (string, error) {
	path, err := Path()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

// Save writes the token with owner-only permissions.
func Save(token string) error {
	token = strings.TrimSpace(token)
	if token == "" {
		return fmt.Errorf("token must not be empty")
	}
	path, err := Path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(token), 0o600)
}

// Generate returns a new 32-byte random token.
func Generate() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// LoadOrCreate returns the stored token, creating and persisting one when the
// file does not exist yet.
func LoadOrCreate() (token, path string, err error) {
	path, err = Path()
	if err != nil {
		return "", "", err
	}
	existing, err := Load()
	if err != nil {
		return "", "", err
	}
	if existing != "" {
		return existing, path, nil
	}
	token, err = Generate()
	if err != nil {
		return "", "", err
	}
	if err := Save(token); err != nil {
		return "", "", err
	}
	return token, path, nil
}

// IsLoopbackURL reports whether raw is an http(s) URL on a loopback host.
func IsLoopbackURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	return isLoopbackHost(u.Hostname())
}

// IsLoopbackAddr reports whether a listen address ("127.0.0.1:8090") is
// loopback. An empty host means all interfaces, which is not loopback.
func IsLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return false
	}
	return isLoopbackHost(host)
}

func isLoopbackHost(host string) bool {
	host = strings.TrimSpace(host)
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
