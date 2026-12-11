package keymap

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Version is the only keymap schema version understood by this package.
const Version = 1

// ErrComplexWhen is returned when a when clause uses anything beyond a single
// field comparison such as `mode == "build"`. Conjunctions, parentheses and
// function calls are deliberately not supported.
var ErrComplexWhen = errors.New("keymap: complex when expressions are not supported (use `field == \"value\"` or `field != \"value\"`)")

// ErrDuplicateKey is returned when two bindings use the same key in the same
// when scope.
var ErrDuplicateKey = errors.New("keymap: duplicate key in the same when scope")

// Binding maps one keyboard shortcut to a catalog command.
type Binding struct {
	ID      string         `json:"id"`
	Key     string         `json:"key"`
	When    string         `json:"when,omitempty"`
	Command string         `json:"command"`
	Args    map[string]any `json:"args,omitempty"`
}

// Config is the on-disk keymap file schema.
type Config struct {
	Version  int       `json:"version"`
	Bindings []Binding `json:"bindings"`
}

// Paths reports where user and project keymap files are read from.
type Paths struct {
	User    string `json:"user"`
	Project string `json:"project"`
}

// Resolution is the effective keymap after applying user > project > default.
type Resolution struct {
	Version  int       `json:"version"`
	Bindings []Binding `json:"bindings"`
	Defaults []Binding `json:"defaults"`
	Paths    Paths     `json:"paths"`
}

// DefaultConfig returns the built-in bindings.
func DefaultConfig() Config {
	return Config{
		Version: Version,
		Bindings: []Binding{
			{ID: "palette.open", Key: "ctrl+shift+p", Command: "palette.open"},
			{ID: "session.new", Key: "ctrl+n", Command: "session.new"},
			{ID: "prompt.submit", Key: "ctrl+enter", Command: "prompt.submit"},
			{ID: "run.stop", Key: "ctrl+.", Command: "run.stop"},
			{ID: "search.file", Key: "ctrl+p", Command: "search.file"},
			{ID: "search.session", Key: "ctrl+shift+f", Command: "search.session"},
			{ID: "settings.open", Key: "ctrl+,", Command: "settings.open"},
			{ID: "diagnostics.open", Key: "ctrl+shift+m", Command: "diagnostics.open"},
			{ID: "session.share", Key: "ctrl+shift+s", Command: "session.share"},
			{ID: "session.compact", Key: "ctrl+alt+c", Command: "session.compact"},
		},
	}
}

// UserPath returns the user keymap file. CREATECODE_KEYMAP overrides the
// default ~/.createcode/keymap.json location.
func UserPath() string {
	if p := strings.TrimSpace(os.Getenv("CREATECODE_KEYMAP")); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".createcode", "keymap.json")
}

// ProjectPath returns the project keymap file for root.
func ProjectPath(root string) string {
	return filepath.Join(root, ".createcode", "keymap.json")
}

var modifierOrder = []string{"ctrl", "alt", "shift", "meta"}

var modifierAliases = map[string]string{
	"ctrl":    "ctrl",
	"control": "ctrl",
	"alt":     "alt",
	"option":  "alt",
	"opt":     "alt",
	"shift":   "shift",
	"meta":    "meta",
	"cmd":     "meta",
	"command": "meta",
	"super":   "meta",
	"win":     "meta",
	"windows": "meta",
}

var keyAliases = map[string]string{
	"esc":      "escape",
	"return":   "enter",
	"del":      "delete",
	"ins":      "insert",
	"pgup":     "pageup",
	"pgdn":     "pagedown",
	"spacebar": "space",
}

var namedKeys = map[string]bool{
	"enter": true, "escape": true, "tab": true, "space": true,
	"backspace": true, "delete": true, "insert": true,
	"home": true, "end": true, "pageup": true, "pagedown": true,
	"up": true, "down": true, "left": true, "right": true,
	"capslock": true, "numlock": true, "scrolllock": true,
	"printscreen": true, "pause": true, "menu": true,
}

var simpleWhen = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*)\s*(==|!=)\s*"([^"]*)"$`)

// NormalizeKey returns the canonical lowercase form with modifiers in
// ctrl, alt, shift, meta order. At most three modifiers are accepted.
func NormalizeKey(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return "", errors.New("keymap: key is required")
	}

	parts := strings.Split(s, "+")
	var modParts []string
	keyPart := ""
	if len(parts) >= 3 && parts[len(parts)-1] == "" && parts[len(parts)-2] == "" {
		modParts = parts[:len(parts)-2]
		keyPart = "+"
	} else {
		keyPart = strings.TrimSpace(parts[len(parts)-1])
		modParts = parts[:len(parts)-1]
	}
	if keyPart == "" {
		return "", fmt.Errorf("keymap: missing key in %q", raw)
	}

	mods := map[string]bool{}
	for _, part := range modParts {
		part = strings.TrimSpace(part)
		if part == "" {
			return "", fmt.Errorf("keymap: empty modifier in %q", raw)
		}
		mod, ok := modifierAliases[part]
		if !ok {
			return "", fmt.Errorf("keymap: unknown modifier %q (allowed: ctrl, alt, shift, meta)", part)
		}
		if mods[mod] {
			return "", fmt.Errorf("keymap: duplicate modifier %q", mod)
		}
		mods[mod] = true
	}
	if len(mods) > 3 {
		return "", fmt.Errorf("keymap: at most three modifiers are allowed, got %d", len(mods))
	}

	if alias, ok := keyAliases[keyPart]; ok {
		keyPart = alias
	}
	if !validKey(keyPart) {
		return "", fmt.Errorf("keymap: unsupported key %q", keyPart)
	}

	out := make([]string, 0, len(mods)+1)
	for _, mod := range modifierOrder {
		if mods[mod] {
			out = append(out, mod)
		}
	}
	out = append(out, keyPart)
	return strings.Join(out, "+"), nil
}

func validKey(key string) bool {
	if key == "" {
		return false
	}
	if len([]rune(key)) == 1 {
		return true
	}
	if namedKeys[key] {
		return true
	}
	if strings.HasPrefix(key, "f") {
		n, err := strconv.Atoi(key[1:])
		return err == nil && n >= 1 && n <= 24
	}
	return false
}

// NormalizeWhen canonicalizes a supported when clause.
func NormalizeWhen(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	m := simpleWhen.FindStringSubmatch(s)
	if m == nil {
		return "", ErrComplexWhen
	}
	return m[1] + " " + m[2] + " \"" + m[3] + "\"", nil
}

// Normalize canonicalizes keys, when clauses and whitespace in place.
// Validate still reports any values that could not be normalized.
func (c *Config) Normalize() {
	for i := range c.Bindings {
		b := &c.Bindings[i]
		b.ID = strings.TrimSpace(b.ID)
		b.Command = strings.TrimSpace(b.Command)
		if key, err := NormalizeKey(b.Key); err == nil {
			b.Key = key
		}
		if when, err := NormalizeWhen(b.When); err == nil {
			b.When = when
		}
	}
}

// Validate checks the schema, catalog references, modifier whitelist and
// duplicate keys within the same when scope.
func (c Config) Validate() error {
	if c.Version != Version {
		return fmt.Errorf("keymap: unsupported version %d (want %d)", c.Version, Version)
	}
	ids := map[string]bool{}
	scopes := map[string]string{}
	for _, b := range c.Bindings {
		if strings.TrimSpace(b.ID) == "" {
			return errors.New("keymap: binding id is required")
		}
		if ids[b.ID] {
			return fmt.Errorf("keymap: duplicate binding id %q", b.ID)
		}
		ids[b.ID] = true

		key, err := NormalizeKey(b.Key)
		if err != nil {
			return fmt.Errorf("binding %q: %w", b.ID, err)
		}
		when, err := NormalizeWhen(b.When)
		if err != nil {
			return fmt.Errorf("binding %q: %w", b.ID, err)
		}
		cmd, ok := CommandByID(b.Command)
		if !ok {
			return fmt.Errorf("binding %q: unknown command %q", b.ID, b.Command)
		}
		if err := validateArgs(cmd, b.Args); err != nil {
			return fmt.Errorf("binding %q: %w", b.ID, err)
		}

		scope := when + "\x00" + key
		if other, ok := scopes[scope]; ok {
			if when == "" {
				return fmt.Errorf("%w: %q and %q both use %q", ErrDuplicateKey, other, b.ID, key)
			}
			return fmt.Errorf("%w: %q and %q both use %q when %s", ErrDuplicateKey, other, b.ID, key, when)
		}
		scopes[scope] = b.ID
	}
	return nil
}

func validateArgs(cmd Command, args map[string]any) error {
	specs := make(map[string]ArgSpec, len(cmd.Args))
	for _, spec := range cmd.Args {
		specs[spec.Name] = spec
		if spec.Required {
			if _, ok := args[spec.Name]; !ok {
				return fmt.Errorf("command %q requires argument %q", cmd.ID, spec.Name)
			}
		}
	}
	for name, value := range args {
		spec, ok := specs[name]
		if !ok {
			return fmt.Errorf("command %q has no argument %q", cmd.ID, name)
		}
		if !validArgValue(spec.Type, value) {
			return fmt.Errorf("argument %q must be %s", name, spec.Type)
		}
	}
	return nil
}

func validArgValue(kind string, value any) bool {
	switch kind {
	case "string":
		_, ok := value.(string)
		return ok
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "integer":
		switch n := value.(type) {
		case int, int32, int64:
			return true
		case float64:
			return n == math.Trunc(n)
		case json.Number:
			_, err := n.Int64()
			return err == nil
		}
		return false
	default:
		return false
	}
}

// Load reads and validates one keymap file. A missing file yields an empty
// version-1 config.
func Load(path string) (Config, error) {
	empty := Config{Version: Version}
	if path == "" {
		return empty, errors.New("keymap: path is empty")
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return empty, nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("keymap: read %s: %w", path, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var cfg Config
	if err := decoder.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("keymap: parse %s: %w", path, err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return Config{}, fmt.Errorf("keymap: parse %s: expected one JSON object", path)
	}
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

// Resolve applies user settings over project settings over defaults. A file
// with a malformed schema is an error; a missing file is ignored.
func Resolve(root string) (Resolution, error) {
	defaults := DefaultConfig()
	defaults.Normalize()
	if err := defaults.Validate(); err != nil {
		return Resolution{}, fmt.Errorf("default keymap: %w", err)
	}

	paths := Paths{User: UserPath(), Project: ProjectPath(root)}
	user, err := Load(paths.User)
	if err != nil {
		return Resolution{}, err
	}
	project, err := Load(paths.Project)
	if err != nil {
		return Resolution{}, err
	}

	type item struct {
		binding Binding
		rank    int
	}
	order := make([]string, 0, len(defaults.Bindings)+len(project.Bindings)+len(user.Bindings))
	byID := map[string]*item{}

	add := func(bindings []Binding, rank int) {
		for _, b := range bindings {
			if existing, ok := byID[b.ID]; ok {
				existing.binding = b
				if rank > existing.rank {
					existing.rank = rank
				}
				continue
			}
			byID[b.ID] = &item{binding: b, rank: rank}
			order = append(order, b.ID)
		}
	}
	add(defaults.Bindings, 0)
	add(project.Bindings, 1)
	add(user.Bindings, 2)

	best := map[string]int{}
	for _, it := range byID {
		scope, _ := NormalizeWhen(it.binding.When)
		key, _ := NormalizeKey(it.binding.Key)
		s := scope + "\x00" + key
		if rank, ok := best[s]; !ok || it.rank > rank {
			best[s] = it.rank
		}
	}

	resolved := make([]Binding, 0, len(order))
	for _, id := range order {
		it := byID[id]
		scope, _ := NormalizeWhen(it.binding.When)
		key, _ := NormalizeKey(it.binding.Key)
		if best[scope+"\x00"+key] != it.rank {
			continue
		}
		resolved = append(resolved, it.binding)
	}

	return Resolution{
		Version:  Version,
		Bindings: resolved,
		Defaults: append([]Binding(nil), defaults.Bindings...),
		Paths:    paths,
	}, nil
}

// SaveUser validates cfg and atomically replaces the user keymap file.
func SaveUser(cfg Config) error {
	path := UserPath()
	if path == "" {
		return errors.New("keymap: user keymap path is unavailable")
	}
	return SaveFile(path, cfg)
}

// SaveFile validates cfg and atomically replaces path.
func SaveFile(path string, cfg Config) error {
	cfg.Normalize()
	if cfg.Bindings == nil {
		cfg.Bindings = []Binding{}
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeAtomic(path, data)
}

func writeAtomic(path string, data []byte) (err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".keymap-*.tmp")
	if err != nil {
		return err
	}
	tmp := file.Name()
	defer func() {
		if err != nil {
			_ = file.Close()
			_ = os.Remove(tmp)
		}
	}()
	if err = file.Chmod(0o600); err != nil {
		return err
	}
	if _, err = file.Write(data); err != nil {
		return err
	}
	if err = file.Sync(); err != nil {
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// SetUserBinding updates or creates one user-level binding. IDs that exist in
// the project or default layers are copied into the user file before the key
// is changed.
func SetUserBinding(root, id, key string) (Config, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Config{}, errors.New("keymap: binding id is required")
	}
	canonical, err := NormalizeKey(key)
	if err != nil {
		return Config{}, err
	}
	path := UserPath()
	if path == "" {
		return Config{}, errors.New("keymap: user keymap path is unavailable")
	}
	user, err := Load(path)
	if err != nil {
		return Config{}, err
	}
	if user.Bindings == nil {
		user.Bindings = []Binding{}
	}
	idx := -1
	for i := range user.Bindings {
		if user.Bindings[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		resolved, err := Resolve(root)
		if err != nil {
			return Config{}, err
		}
		for _, b := range resolved.Bindings {
			if b.ID == id {
				user.Bindings = append(user.Bindings, b)
				idx = len(user.Bindings) - 1
				break
			}
		}
		if idx < 0 {
			return Config{}, fmt.Errorf("keymap: unknown binding %q", id)
		}
	}
	user.Version = Version
	user.Bindings[idx].Key = canonical
	if err := SaveUser(user); err != nil {
		return Config{}, err
	}
	return user, nil
}

// ResetUser removes the user keymap file. Missing files are not an error.
func ResetUser() (string, error) {
	path := UserPath()
	if path == "" {
		return "", errors.New("keymap: user keymap path is unavailable")
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return path, err
	}
	return path, nil
}
