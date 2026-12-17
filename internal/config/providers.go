package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
)

type CustomProvider struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	BaseURL  string `json:"baseURL"`
	Protocol string `json:"protocol"`
}

func (p CustomProvider) KeyName() string { return "custom-" + p.ID }

func validCustomProvider(p CustomProvider) bool {
	p.ID = strings.TrimSpace(p.ID)
	if p.ID == "" || !validProviderName(p.KeyName()) {
		return false
	}
	if strings.TrimSpace(p.Name) == "" {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(p.Protocol)) {
	case "openai", "anthropic":
	default:
		return false
	}
	if _, err := normalizeCustomBaseURL(p.BaseURL); err != nil {
		return false
	}
	return true
}

// CustomProviders reads the user's own list; a project can not add to it.
func CustomProviders() []CustomProvider {
	return DecodeCustomProviders(readConfigFileAt(UserConfigPath())["providers.custom"])
}

// DecodeCustomProviders parses the stored list and skips entries that are not usable.
func DecodeCustomProviders(raw string) []CustomProvider {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil
	}
	out := make([]CustomProvider, 0, len(items))
	for _, item := range items {
		var p CustomProvider
		if err := json.Unmarshal(item, &p); err != nil {
			continue
		}
		p.ID = strings.TrimSpace(p.ID)
		p.Name = strings.TrimSpace(p.Name)
		p.BaseURL = strings.TrimSpace(p.BaseURL)
		p.Protocol = strings.ToLower(strings.TrimSpace(p.Protocol))
		if !validCustomProvider(p) {
			continue
		}
		out = append(out, p)
	}
	return out
}

func EncodeCustomProviders(providers []CustomProvider) (string, error) {
	if len(providers) == 0 {
		return "[]", nil
	}
	data, err := json.Marshal(providers)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// matchProviderURL normalises a URL for exact comparison: trimmed, trailing
// slashes removed, and scheme and host lower-cased.
func matchProviderURL(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || containsControl(raw) {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", false
	}
	path := strings.TrimRight(u.EscapedPath(), "/")
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host) + path, true
}

func normalizeCustomBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("provider URL is required")
	}
	if containsControl(raw) {
		return "", errors.New("provider URL must not contain control characters")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("provider URL must be an absolute HTTP or HTTPS URL")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", errors.New("provider URL must be an absolute HTTP or HTTPS URL")
	}
	if u.Host == "" {
		return "", errors.New("provider URL must include a host")
	}
	if u.User != nil {
		return "", errors.New("provider URL must not contain credentials")
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", errors.New("provider URL must not contain query parameters or a fragment")
	}
	path := strings.TrimRight(u.Path, "/")
	if path != "" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	u.Path = path
	u.RawPath = ""
	u.User = nil
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	u.Scheme = scheme
	u.Host = strings.ToLower(u.Host)
	return u.String(), nil
}

// SameProviderURL reports that two addresses name the same endpoint.
func SameProviderURL(a, b string) bool {
	left, ok := matchProviderURL(a)
	right, okRight := matchProviderURL(b)
	return ok && okRight && left == right
}

// UserBaseURL is the endpoint from the environment or the user's settings,
// without resolving any key.
func UserBaseURL() string {
	if value := strings.TrimSpace(os.Getenv("CREATECODE_BASE_URL")); value != "" {
		return value
	}
	return strings.TrimSpace(readConfigFileAt(UserConfigPath())["base_url"])
}

func CustomProviderForURL(raw string) (CustomProvider, bool) {
	target, ok := matchProviderURL(raw)
	if !ok {
		return CustomProvider{}, false
	}
	for _, p := range CustomProviders() {
		if stored, ok := matchProviderURL(p.BaseURL); ok && stored == target {
			return p, true
		}
	}
	return CustomProvider{}, false
}

func NormalizeProviderURL(raw, protocol string) (string, error) {
	base, err := normalizeCustomBaseURL(raw)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(base)
	if err != nil {
		return "", errors.New("provider URL must be an absolute HTTP or HTTPS URL")
	}
	path := strings.TrimRight(u.Path, "/")
	lowerPath := strings.ToLower(path)
	switch strings.ToLower(strings.TrimSpace(protocol)) {
	case "openai":
		if strings.HasSuffix(lowerPath, "/chat/completions") {
			path = path[:len(path)-len("/chat/completions")]
		}
	case "anthropic":
		for _, suffix := range []string{"/v1/messages", "/messages", "/v1"} {
			if strings.HasSuffix(lowerPath, suffix) {
				path = path[:len(path)-len(suffix)]
				break
			}
		}
	default:
		return "", fmt.Errorf("unsupported provider protocol %q", protocol)
	}
	path = strings.TrimRight(path, "/")
	u.Path = path
	u.RawPath = ""
	u.RawQuery = ""
	u.Fragment = ""
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	return u.String(), nil
}

func PlainHTTPAllowed(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" || containsControl(raw) {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme == "https" {
		return true
	}
	if scheme != "http" {
		return false
	}
	host := strings.ToLower(strings.Trim(u.Hostname(), "[]"))
	if host == "localhost" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
			return true
		}
		if ip4 := ip.To4(); ip4 != nil && ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return true
		}
		return false
	}
	if !strings.Contains(host, ".") {
		return true
	}
	for _, suffix := range []string{".local", ".lan", ".internal", ".ts.net"} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}

func containsControl(value string) bool {
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}
