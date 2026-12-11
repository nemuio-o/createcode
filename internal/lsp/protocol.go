package lsp

import (
	"bytes"
	"encoding/json"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
)

// Location is a resolved source position. Line and Column are 1-based.
type Location struct {
	Path   string
	Line   int
	Column int
}

// Diagnostic is one problem reported for a file. Line and Column are 1-based.
type Diagnostic struct {
	Path     string
	Line     int
	Column   int
	Severity string
	Message  string
	Source   string
}

type outgoing struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  any             `json:"params,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type rng struct {
	Start position `json:"start"`
	End   position `json:"end"`
}

type lspLocation struct {
	URI   string `json:"uri"`
	Range rng    `json:"range"`
}

type publishDiagnosticsParams struct {
	URI         string          `json:"uri"`
	Diagnostics []rawDiagnostic `json:"diagnostics"`
}

type rawDiagnostic struct {
	Range    rng    `json:"range"`
	Severity int    `json:"severity"`
	Source   string `json:"source"`
	Message  string `json:"message"`
}

func parseLocations(raw json.RawMessage) ([]Location, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil, nil
	}
	if trimmed[0] == '[' {
		var items []json.RawMessage
		if err := json.Unmarshal(trimmed, &items); err != nil {
			return nil, err
		}
		out := make([]Location, 0, len(items))
		for _, item := range items {
			loc, ok, err := parseLocation(item)
			if err != nil {
				return nil, err
			}
			if ok {
				out = append(out, loc)
			}
		}
		return out, nil
	}
	loc, ok, err := parseLocation(trimmed)
	if err != nil || !ok {
		return nil, err
	}
	return []Location{loc}, nil
}

func parseLocation(raw json.RawMessage) (Location, bool, error) {
	var loc struct {
		URI                  string `json:"uri"`
		TargetURI            string `json:"targetUri"`
		Range                rng    `json:"range"`
		TargetSelectionRange rng    `json:"targetSelectionRange"`
	}
	if err := json.Unmarshal(raw, &loc); err != nil {
		return Location{}, false, err
	}
	uri, rg := loc.URI, loc.Range
	if uri == "" {
		uri, rg = loc.TargetURI, loc.TargetSelectionRange
	}
	if uri == "" {
		return Location{}, false, nil
	}
	return Location{
		Path:   pathFromURI(uri),
		Line:   rg.Start.Line + 1,
		Column: rg.Start.Character + 1,
	}, true, nil
}

func severityName(n int) string {
	switch n {
	case 1:
		return "error"
	case 2:
		return "warning"
	case 3:
		return "information"
	case 4:
		return "hint"
	default:
		return "diagnostic"
	}
}

func uriFromPath(p string) string {
	if p == "" {
		return ""
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = p
	}
	slash := filepath.ToSlash(abs)
	if runtime.GOOS == "windows" {
		if strings.HasPrefix(slash, "//") {
			host, rest, _ := strings.Cut(strings.TrimPrefix(slash, "//"), "/")
			return (&url.URL{Scheme: "file", Host: host, Path: "/" + rest}).String()
		}
		if !strings.HasPrefix(slash, "/") {
			slash = "/" + slash
		}
		if len(slash) >= 3 && slash[2] == ':' {
			slash = "/" + strings.ToUpper(slash[1:2]) + slash[2:]
		}
	}
	return (&url.URL{Scheme: "file", Path: slash}).String()
}

func pathFromURI(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "file" {
		return raw
	}
	if runtime.GOOS == "windows" {
		if u.Host != "" {
			return `\\` + u.Host + filepath.FromSlash(u.Path)
		}
		return filepath.FromSlash(strings.TrimPrefix(u.Path, "/"))
	}
	return u.Path
}

// pathKey canonicalizes a path so a client URI and a server URI for the same
// file map to one key (gopls rewrites drive letters to upper case).
func pathKey(p string) string {
	p = filepath.Clean(p)
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}
