package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const DefaultSecretName = "api_key"

func SecretsPath() string {
	if p := strings.TrimSpace(os.Getenv("CREATECODE_SECRETS")); p != "" {
		return p
	}
	cfg := UserConfigPath()
	if cfg == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(cfg), "secrets.json")
}

type SecretEntry struct {
	Name       string
	Value      string
	Unreadable bool
}

func LoadSecrets() (map[string]string, error) {
	store, err := loadSecretStoreMigrating()
	if err != nil {
		return nil, err
	}
	defer store.wipe()
	return readableSecrets(store), nil
}

func readableSecrets(store *secretStore) map[string]string {
	out := map[string]string{}
	for name, entry := range store.entries {
		if entry.ok {
			out[name] = entry.value
		}
	}
	return out
}

func GetSecret(name string) (string, error) {
	store, err := LoadSecrets()
	if err != nil {
		return "", err
	}
	return store[name], nil
}

func SetSecret(name, value string) error {
	if !validSecretName(name) {
		return fmt.Errorf("invalid secret name %q", name)
	}
	if err := validateSecretValue(value); err != nil {
		return err
	}
	return updateSecretStore(func(store *secretStore) error {
		store.entries[name] = &secretEntry{value: value, ok: true}
		return nil
	})
}

func validateSecretValue(value string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("secret value must not be empty")
	}
	if strings.ContainsAny(value, "\r\n") {
		return fmt.Errorf("secret value must not contain newlines")
	}
	return nil
}

func updateSecretValues(fn func(values map[string]string, unreadable map[string]bool) error) error {
	return updateSecretStore(func(store *secretStore) error {
		values := readableSecrets(store)
		unreadable := map[string]bool{}
		for name, entry := range store.entries {
			if !entry.ok {
				unreadable[name] = true
			}
		}
		if err := fn(values, unreadable); err != nil {
			return err
		}
		for name, entry := range store.entries {
			if entry.ok {
				if _, keep := values[name]; !keep {
					delete(store.entries, name)
				}
			}
		}
		for name, value := range values {
			store.entries[name] = &secretEntry{value: value, ok: true}
		}
		return nil
	})
}

func KeyPool(provider string) ([]string, error) {
	if !validProviderName(provider) {
		return nil, fmt.Errorf("invalid provider name %q", provider)
	}
	store, err := LoadSecrets()
	if err != nil {
		return nil, err
	}
	names := providerKeyNames(store, provider)
	keys := make([]string, 0, len(names))
	for _, name := range names {
		if key := strings.TrimSpace(store[name]); key != "" {
			keys = append(keys, key)
		}
	}
	return keys, nil
}

func AddSecretKey(provider, value string) (int, error) {
	if !validProviderName(provider) {
		return 0, fmt.Errorf("invalid provider name %q", provider)
	}
	if err := validateSecretValue(value); err != nil {
		return 0, err
	}
	index := 0
	err := updateSecretValues(func(store map[string]string, unreadable map[string]bool) error {

		all := map[string]string{}
		for name := range unreadable {
			all[name] = ""
		}
		for name, value := range store {
			all[name] = value
		}
		names := providerKeyNames(all, provider)
		index = 1
		if len(names) > 0 {
			index = maxProviderKeyIndex(names) + 1
		}
		store[providerKeyName(provider, index)] = value
		return nil
	})
	if err != nil {
		return 0, err
	}
	return index, nil
}

func ReplaceSecretKey(provider, value string) (int, error) {
	if !validProviderName(provider) {
		return 0, fmt.Errorf("invalid provider name %q", provider)
	}
	if err := validateSecretValue(value); err != nil {
		return 0, err
	}
	err := updateSecretValues(func(store map[string]string, _ map[string]bool) error {
		for _, name := range providerKeyNames(store, provider) {
			delete(store, name)
		}
		store[provider] = value
		return nil
	})
	if err != nil {
		return 0, err
	}
	return 1, nil
}

var errNothingRemoved = fmt.Errorf("nothing to remove")

func RemoveSecretKeys(provider string, index int) (int, error) {
	if !validProviderName(provider) {
		return 0, fmt.Errorf("invalid provider name %q", provider)
	}
	if index < 0 {
		return 0, fmt.Errorf("key index must be >= 1 (or 0 to remove all keys)")
	}
	removed := 0
	err := updateSecretValues(func(store map[string]string, _ map[string]bool) error {
		names := providerKeyNames(store, provider)
		if index == 0 {
			if len(names) == 0 {
				return errNothingRemoved
			}
			for _, name := range names {
				delete(store, name)
			}
			removed = len(names)
			return nil
		}
		if index > len(names) {
			return fmt.Errorf("key index %d out of range (provider %q has %d keys)", index, provider, len(names))
		}
		delete(store, names[index-1])
		removed = 1
		return nil
	})
	if err == errNothingRemoved {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return removed, nil
}

type SecretKeyGroup struct {
	Provider string
	Keys     []string
}

func SecretKeyGroups() ([]SecretKeyGroup, error) {
	store, err := LoadSecrets()
	if err != nil {
		return nil, err
	}
	providers := map[string]bool{}
	for name := range store {
		provider, _ := splitProviderKeyName(name)
		providers[provider] = true
	}
	names := make([]string, 0, len(providers))
	for provider := range providers {
		names = append(names, provider)
	}
	sort.Strings(names)
	groups := make([]SecretKeyGroup, 0, len(names))
	for _, provider := range names {
		keys := make([]string, 0)
		for _, name := range providerKeyNames(store, provider) {
			if key := strings.TrimSpace(store[name]); key != "" {
				keys = append(keys, key)
			}
		}
		if len(keys) > 0 {
			groups = append(groups, SecretKeyGroup{Provider: provider, Keys: keys})
		}
	}
	return groups, nil
}
func providerKeyName(provider string, index int) string {
	if index <= 1 {
		return provider
	}
	return fmt.Sprintf("%s#%d", provider, index)
}

func splitProviderKeyName(name string) (string, int) {
	if i := strings.LastIndexByte(name, '#'); i > 0 {
		if n, err := strconv.Atoi(name[i+1:]); err == nil && n >= 2 {
			return name[:i], n
		}
	}
	return name, 1
}

func providerKeyNames(store map[string]string, provider string) []string {
	type entry struct {
		name  string
		index int
	}
	entries := make([]entry, 0)
	for name := range store {
		if p, index := splitProviderKeyName(name); p == provider {
			entries = append(entries, entry{name: name, index: index})
		}
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].index != entries[j].index {
			return entries[i].index < entries[j].index
		}
		return entries[i].name < entries[j].name
	})
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.name)
	}
	return out
}

func maxProviderKeyIndex(names []string) int {
	max := 0
	for _, name := range names {
		if _, index := splitProviderKeyName(name); index > max {
			max = index
		}
	}
	return max
}

func KeysAuditPath() string {
	if p := strings.TrimSpace(os.Getenv("CREATECODE_KEY_AUDIT")); p != "" {
		return p
	}
	cfg := UserConfigPath()
	if cfg == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(cfg), "audit", "keys.log")
}

func AppendKeyAudit(provider string, index int, reason string) error {
	path := KeysAuditPath()
	if path == "" {
		return fmt.Errorf("cannot locate the key audit directory")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, "provider=%s index=%d reason=%s\n", auditField(provider), index, auditField(reason))
	return err
}

func auditField(value string) string {
	return strings.Join(strings.Fields(value), "_")
}

func RemoveSecret(name string) error {
	store, err := loadSecretStoreMigrating()
	if err != nil {
		return err
	}
	_, exists := store.entries[name]
	store.wipe()
	if !exists {
		return nil
	}
	return updateSecretStore(func(store *secretStore) error {
		delete(store.entries, name)
		return nil
	})
}

func SecretNames() ([]string, error) {
	store, err := loadSecretStoreMigrating()
	if err != nil {
		return nil, err
	}
	defer store.wipe()
	names := make([]string, 0, len(store.entries))
	for name := range store.entries {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

func ListSecrets() ([]SecretEntry, error) {
	store, err := loadSecretStoreMigrating()
	if err != nil {
		return nil, err
	}
	defer store.wipe()
	out := make([]SecretEntry, 0, len(store.entries))
	for name, entry := range store.entries {
		item := SecretEntry{Name: name}
		if entry.ok {
			item.Value = entry.value
		} else {
			item.Unreadable = true
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func MaskSecret(value string) string {
	if len(value) <= 4 {
		return "****"
	}
	return "****" + value[len(value)-4:]
}

func validSecretName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '_' || r == '-' || r == '.' || r == '#':
		default:
			return false
		}
	}
	return true
}

func validProviderName(name string) bool {
	return validSecretName(name) && !strings.ContainsRune(name, '#')
}

func storedSecret(name string) string {
	value, err := GetSecret(name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(value)
}
