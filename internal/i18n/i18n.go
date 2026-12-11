// Package i18n provides the small message catalog used by the CLI and the
// serve API. Catalogs are embedded so a binary always carries every language.
package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

// DefaultLang is used when no flag or environment variable selects a language.
const DefaultLang = "en"

var supported = []string{"en", "ja"}

//go:embed locales/*.json
var files embed.FS

var catalogs = loadCatalogs()

func loadCatalogs() map[string]map[string]string {
	out := make(map[string]map[string]string, len(supported))
	for _, lang := range supported {
		data, err := files.ReadFile("locales/" + lang + ".json")
		if err != nil {
			panic(fmt.Sprintf("i18n: read %s catalog: %v", lang, err))
		}
		cat := map[string]string{}
		if err := json.Unmarshal(data, &cat); err != nil {
			panic(fmt.Sprintf("i18n: parse %s catalog: %v", lang, err))
		}
		out[lang] = cat
	}
	return out
}

// Normalize maps a locale tag to a supported catalog name. Everything that is
// not Japanese falls back to English so an unknown LANG never breaks a command.
func Normalize(lang string) string {
	lang = strings.ToLower(strings.TrimSpace(lang))
	if strings.HasPrefix(lang, "ja") {
		return "ja"
	}
	return DefaultLang
}

// Resolve picks the effective language. Order: explicit flag, CREATECODE_LANG,
// LC_ALL, LANG, then DefaultLang. LC_ALL wins over LANG per POSIX convention.
func Resolve(flag string) string {
	if strings.TrimSpace(flag) != "" {
		return Normalize(flag)
	}
	if v := strings.TrimSpace(os.Getenv("CREATECODE_LANG")); v != "" {
		return Normalize(v)
	}
	if v := strings.TrimSpace(os.Getenv("LC_ALL")); v != "" {
		return Normalize(v)
	}
	if v := strings.TrimSpace(os.Getenv("LANG")); v != "" {
		return Normalize(v)
	}
	return DefaultLang
}

// T translates key into lang. Unknown keys return the key itself (or the
// English text when only that catalog has the key) and never panic.
//
// Placeholders use the {name} form. Args may be a map[string]string,
// a map[string]any, or alternating name/value pairs:
//
//	i18n.T("ja", "doctor.config.fail", "error", err)
//	i18n.T("ja", "doctor.config.fail", map[string]any{"error": err})
func T(lang, key string, args ...any) string {
	cat := catalogs[Normalize(lang)]
	msg, ok := cat[key]
	if !ok {
		msg, ok = catalogs[DefaultLang][key]
	}
	if !ok {
		return key
	}
	return replace(msg, args)
}

func replace(msg string, args []any) string {
	if len(args) == 0 {
		return msg
	}
	values := map[string]string{}
	if len(args) == 1 {
		switch m := args[0].(type) {
		case map[string]string:
			for k, v := range m {
				values[k] = v
			}
		case map[string]any:
			for k, v := range m {
				values[k] = fmt.Sprint(v)
			}
		default:
			return msg
		}
	} else {
		for i := 0; i+1 < len(args); i += 2 {
			values[fmt.Sprint(args[i])] = fmt.Sprint(args[i+1])
		}
	}
	if len(values) == 0 {
		return msg
	}
	var b strings.Builder
	for {
		start := strings.IndexByte(msg, '{')
		if start < 0 {
			b.WriteString(msg)
			break
		}
		end := strings.IndexByte(msg[start:], '}')
		if end < 0 {
			b.WriteString(msg)
			break
		}
		b.WriteString(msg[:start])
		name := msg[start+1 : start+end]
		if v, ok := values[name]; ok {
			b.WriteString(v)
		} else {
			b.WriteString(msg[start : start+end+1])
		}
		msg = msg[start+end+1:]
	}
	return b.String()
}

// Keys returns the sorted key set of a catalog. Tests use it to keep en and ja
// in sync.
func Keys(lang string) []string {
	cat := catalogs[Normalize(lang)]
	keys := make([]string, 0, len(cat))
	for k := range cat {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Languages returns the supported catalog names.
func Languages() []string {
	out := make([]string, len(supported))
	copy(out, supported)
	return out
}
