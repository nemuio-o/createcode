package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// Trust records one server definition the user allowed to run. Digest binds
// the grant to the definition content, so editing a trusted server revokes it.
type Trust struct {
	Source string `json:"source"`
	Name   string `json:"name"`
	Digest string `json:"digest,omitempty"`
}

// TrustList is the allowlist for one workspace. It lives in the user config
// directory so a cloned repository cannot bring its own trust with it.
type TrustList struct {
	Allowed []Trust `json:"allowed"`
	// Disabled records user-owned enable/disable overrides for servers whose
	// definition file cannot store the flag (external sources). Entries carry
	// only Source and Name; the definition itself is untouched.
	Disabled []Trust `json:"disabled,omitempty"`
}

// ExternallyDisabled reports whether the user disabled (source, name) through
// the external override list.
func (t TrustList) ExternallyDisabled(source, name string) bool {
	for _, d := range t.Disabled {
		if d.Source == source && d.Name == name {
			return true
		}
	}
	return false
}

func canonicalRoot(root string) string {
	p, err := filepath.Abs(root)
	if err != nil {
		p = filepath.Clean(root)
	}
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		p = resolved
	}
	p = filepath.Clean(p)
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

func trustPath(root string) (string, error) {
	cfg, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(canonicalRoot(root)))
	return filepath.Join(cfg, "createcode", "trust", hex.EncodeToString(sum[:])[:16], "mcp-trust.json"), nil
}

// LoadTrust reads the allowlist; a missing or unreadable file yields an empty
// list.
func LoadTrust(root string) TrustList {
	var t TrustList
	path, err := trustPath(root)
	if err != nil {
		return t
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return t
	}
	_ = json.Unmarshal(data, &t)
	return t
}

// loadTrustStrict is the mutator-side loader: a missing file means an empty
// list, but an unreadable or corrupt file must abort the write instead of
// silently discarding every other grant.
func loadTrustStrict(root string) (TrustList, error) {
	var t TrustList
	path, err := trustPath(root)
	if err != nil {
		return t, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return t, nil
		}
		return t, err
	}
	if err := json.Unmarshal(data, &t); err != nil {
		return t, err
	}
	return t, nil
}

// Get returns the allowlist entry for (source, name).
func (t TrustList) Get(source, name string) (Trust, bool) {
	for _, a := range t.Allowed {
		if a.Source == source && a.Name == name {
			return a, true
		}
	}
	return Trust{}, false
}

// Matches reports whether (source, name) is allowed for exactly this digest.
func (t TrustList) Matches(source, name, digest string) bool {
	a, ok := t.Get(source, name)
	return ok && a.Digest != "" && a.Digest == digest
}

// Has reports whether the (source, name) pair was allowed.
func (t TrustList) Has(source, name string) bool {
	_, ok := t.Get(source, name)
	return ok
}

// Set adds or removes an allowlist entry and persists the list.
func (t *TrustList) Set(root, source, name string, allowed bool, digest string) error {
	next := make([]Trust, 0, len(t.Allowed)+1)
	for _, a := range t.Allowed {
		if a.Source == source && a.Name == name {
			continue
		}
		next = append(next, a)
	}
	if allowed {
		next = append(next, Trust{Source: source, Name: name, Digest: digest})
	}
	return t.save(root, next)
}

// Remove deletes every allowlist entry with name, whatever its source, so a
// revoked server cannot stay trusted through a stale entry from another source.
func (t *TrustList) Remove(root, name string) error {
	next := make([]Trust, 0, len(t.Allowed))
	for _, a := range t.Allowed {
		if a.Name == name {
			continue
		}
		next = append(next, a)
	}
	return t.save(root, next)
}

func (t *TrustList) save(root string, next []Trust) error {
	sort.Slice(next, func(i, j int) bool {
		if next[i].Source != next[j].Source {
			return next[i].Source < next[j].Source
		}
		return next[i].Name < next[j].Name
	})
	t.Allowed = next
	return SaveTrust(root, *t)
}

// SetExternalEnabled records a user-owned enable/disable override for a server
// defined by an external source (e.g. .mcp.json or a Claude config). The
// definition file is never modified; the override lives next to the trust list
// under the same lock and save path.
func SetExternalEnabled(root, source, name string, enabled bool) error {
	return withConfigLock(root, nil, func() error {
		tl, err := loadTrustStrict(root)
		if err != nil {
			return err
		}
		next := make([]Trust, 0, len(tl.Disabled)+1)
		for _, d := range tl.Disabled {
			if d.Source == source && d.Name == name {
				continue
			}
			next = append(next, d)
		}
		if !enabled {
			next = append(next, Trust{Source: source, Name: name})
		}
		sort.Slice(next, func(i, j int) bool {
			if next[i].Source != next[j].Source {
				return next[i].Source < next[j].Source
			}
			return next[i].Name < next[j].Name
		})
		tl.Disabled = next
		return SaveTrust(root, tl)
	})
}

// SaveTrust writes the allowlist under the user config directory.
func SaveTrust(root string, t TrustList) error {
	path, err := trustPath(root)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".mcp-trust-*.tmp")
	if err != nil {
		return err
	}
	name := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}
