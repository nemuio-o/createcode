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

type Trust struct {
	Source string `json:"source"`
	Name   string `json:"name"`
	Digest string `json:"digest,omitempty"`
}

type TrustList struct {
	Allowed []Trust `json:"allowed"`

	Disabled []Trust `json:"disabled,omitempty"`
}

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

func (t TrustList) Get(source, name string) (Trust, bool) {
	for _, a := range t.Allowed {
		if a.Source == source && a.Name == name {
			return a, true
		}
	}
	return Trust{}, false
}

func (t TrustList) Matches(source, name, digest string) bool {
	a, ok := t.Get(source, name)
	return ok && a.Digest != "" && a.Digest == digest
}

func (t TrustList) Has(source, name string) bool {
	_, ok := t.Get(source, name)
	return ok
}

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

// ForgetTrust drops any trust entry for one source and server name.
func ForgetTrust(root, source, name string) error {
	return withConfigLock(root, nil, func() error {
		tl, err := loadTrustStrict(root)
		if err != nil {
			return err
		}
		allowed := make([]Trust, 0, len(tl.Allowed))
		for _, a := range tl.Allowed {
			if a.Source == source && a.Name == name {
				continue
			}
			allowed = append(allowed, a)
		}
		if len(tl.Disabled) > 0 {
			disabled := make([]Trust, 0, len(tl.Disabled))
			for _, d := range tl.Disabled {
				if d.Source == source && d.Name == name {
					continue
				}
				disabled = append(disabled, d)
			}
			tl.Disabled = disabled
		}
		return tl.save(root, allowed)
	})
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
