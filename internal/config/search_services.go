package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxCustomSearches bounds the user's own web search list.
const MaxCustomSearches = 20

// CustomSearch is a web search service the user defined.
type CustomSearch struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	URL    string `json:"url"`
	Format string `json:"format"`

	// Used only when Format is "json".
	Method       string `json:"method,omitempty"`
	QueryParam   string `json:"queryParam,omitempty"`
	KeyIn        string `json:"keyIn,omitempty"`
	KeyName      string `json:"keyName,omitempty"`
	ResultsPath  string `json:"resultsPath,omitempty"`
	TitleField   string `json:"titleField,omitempty"`
	URLField     string `json:"urlField,omitempty"`
	SnippetField string `json:"snippetField,omitempty"`
}

func (c CustomSearch) SecretName() string { return "search-" + c.ID }

// CustomSearches reads the user's own list; a project can not add to it.
func CustomSearches() []CustomSearch {
	return DecodeCustomSearches(readConfigFileAt(UserConfigPath())["search.custom"])
}

// DecodeCustomSearches parses the stored list and skips entries that are not usable.
func DecodeCustomSearches(raw string) []CustomSearch {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil
	}
	out := make([]CustomSearch, 0, len(items))
	for _, item := range items {
		var c CustomSearch
		if err := json.Unmarshal(item, &c); err != nil {
			continue
		}
		normalized, err := NormalizeCustomSearch(c)
		if err != nil {
			continue
		}
		out = append(out, normalized)
		if len(out) >= MaxCustomSearches {
			break
		}
	}
	return out
}

func EncodeCustomSearches(searches []CustomSearch) (string, error) {
	if len(searches) == 0 {
		return "[]", nil
	}
	data, err := json.Marshal(searches)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// NormalizeCustomSearch applies defaults and validates one entry.
func NormalizeCustomSearch(c CustomSearch) (CustomSearch, error) {
	c.ID = strings.TrimSpace(c.ID)
	c.Name = strings.TrimSpace(c.Name)
	c.URL = strings.TrimSpace(c.URL)
	c.Format = strings.ToLower(strings.TrimSpace(c.Format))
	c.Method = strings.ToUpper(strings.TrimSpace(c.Method))
	c.QueryParam = strings.TrimSpace(c.QueryParam)
	c.KeyIn = strings.ToLower(strings.TrimSpace(c.KeyIn))
	c.KeyName = strings.TrimSpace(c.KeyName)
	c.ResultsPath = strings.TrimSpace(c.ResultsPath)
	c.TitleField = strings.TrimSpace(c.TitleField)
	c.URLField = strings.TrimSpace(c.URLField)
	c.SnippetField = strings.TrimSpace(c.SnippetField)

	if c.ID != "" && !validCustomSearchID(c.ID) {
		return CustomSearch{}, errors.New("search service id is invalid")
	}
	if !validSearchDisplayName(c.Name) {
		return CustomSearch{}, errors.New("name must contain 1 to 60 printable characters")
	}
	switch c.Format {
	case "searxng", "brave", "tavily", "exa", "serper":
		c.Method, c.QueryParam, c.KeyIn, c.KeyName = "", "", "", ""
		c.ResultsPath, c.TitleField, c.URLField, c.SnippetField = "", "", "", ""
		normalized, err := normalizeSearchEndpointURL(c.URL, c.Format, "", "", "")
		if err != nil {
			return CustomSearch{}, err
		}
		c.URL = normalized
		return c, nil
	case "json":
	default:
		return CustomSearch{}, errors.New("format must be searxng, brave, tavily, exa, serper, or json")
	}

	if c.Method == "" {
		c.Method = "GET"
	}
	if c.Method != "GET" && c.Method != "POST" {
		return CustomSearch{}, errors.New("method must be GET or POST")
	}
	if c.QueryParam == "" {
		c.QueryParam = "q"
	}
	if !validHeaderOrParamName(c.QueryParam) {
		return CustomSearch{}, errors.New("queryParam must be a token of at most 64 characters")
	}
	if c.KeyIn == "" {
		c.KeyIn = "header"
	}
	if c.KeyIn != "header" && c.KeyIn != "query" {
		return CustomSearch{}, errors.New("keyIn must be header or query")
	}
	if c.KeyName == "" {
		c.KeyName = "Authorization"
	}
	if !validHeaderOrParamName(c.KeyName) {
		return CustomSearch{}, errors.New("keyName must be a token of at most 64 characters")
	}
	if c.KeyIn == "header" && reservedHeader(c.KeyName) {
		return CustomSearch{}, fmt.Errorf("keyName %q cannot be used as a header", c.KeyName)
	}
	if c.ResultsPath == "" {
		c.ResultsPath = "results"
	}
	// "." is stored as it is: an empty path would read back as the default.
	if c.ResultsPath != "." && !validDottedField(c.ResultsPath) {
		return CustomSearch{}, errors.New("resultsPath must be dotted token names")
	}
	if c.TitleField == "" {
		c.TitleField = "title"
	}
	if c.URLField == "" {
		c.URLField = "url"
	}
	if c.SnippetField == "" {
		c.SnippetField = "snippet"
	}
	for label, value := range map[string]string{
		"titleField": c.TitleField, "urlField": c.URLField, "snippetField": c.SnippetField,
	} {
		if !validDottedField(value) {
			return CustomSearch{}, fmt.Errorf("%s must be dotted token names", label)
		}
	}
	normalized, err := normalizeSearchEndpointURL(c.URL, "json", c.KeyIn, c.KeyName, c.QueryParam)
	if err != nil {
		return CustomSearch{}, err
	}
	c.URL = normalized
	return c, nil
}

func normalizeSearchEndpointURL(raw, format, keyIn, keyName, queryParam string) (string, error) {
	if raw == "" {
		return "", errors.New("URL is required")
	}
	if containsControl(raw) {
		return "", errors.New("URL must not contain control characters")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("URL must be an absolute HTTP or HTTPS URL")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", errors.New("URL must be an absolute HTTP or HTTPS URL")
	}
	if u.Host == "" {
		return "", errors.New("URL must include a host")
	}
	if u.User != nil {
		return "", errors.New("URL must not contain credentials")
	}
	if u.Fragment != "" {
		return "", errors.New("URL must not contain a fragment")
	}
	if format != "json" {
		if u.RawQuery != "" || u.ForceQuery {
			return "", errors.New("URL must not contain query parameters")
		}
	} else if u.RawQuery != "" {
		values, parseErr := url.ParseQuery(u.RawQuery)
		if parseErr != nil {
			return "", errors.New("URL query is invalid")
		}
		if keyIn == "query" && keyName != "" && values.Has(keyName) {
			return "", errors.New("enter the key in the key field, not in the URL")
		}
		if queryParam != "" && values.Has(queryParam) {
			return "", errors.New("URL must not set the query parameter used for the search text")
		}
	}
	// Only a SearXNG address is a base to build on; others are called as written.
	if format == "searxng" {
		path := strings.TrimRight(u.Path, "/")
		if strings.HasSuffix(strings.ToLower(path), "/search") {
			path = strings.TrimRight(path[:len(path)-len("/search")], "/")
		}
		u.Path = path
		u.RawPath = ""
	}
	u.User = nil
	u.Fragment = ""
	u.Scheme = scheme
	u.Host = strings.ToLower(u.Host)
	if format != "json" {
		u.RawQuery = ""
		u.ForceQuery = false
	}
	return u.String(), nil
}

func validCustomSearchID(id string) bool {
	if len(id) <= len("custom-") || len(id) > 64 || !strings.HasPrefix(id, "custom-") {
		return false
	}
	for _, r := range id {
		if !isTokenChar(r) {
			return false
		}
	}
	return true
}

func validSearchDisplayName(name string) bool {
	if !utf8.ValidString(name) {
		return false
	}
	if n := utf8.RuneCountInString(name); n < 1 || n > 60 {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func validHeaderOrParamName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for _, r := range name {
		if !isTokenChar(r) {
			return false
		}
	}
	return true
}

func validDottedField(path string) bool {
	if path == "" {
		return true
	}
	for _, part := range strings.Split(path, ".") {
		if !validHeaderOrParamName(part) {
			return false
		}
	}
	return true
}

func isTokenChar(r rune) bool {
	if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
		return true
	}
	return strings.ContainsRune("!#$%&'*+-.^_`|~", r)
}

func reservedHeader(name string) bool {
	switch strings.ToLower(name) {
	case "host", "content-length", "transfer-encoding", "connection", "cookie":
		return true
	}
	return false
}
