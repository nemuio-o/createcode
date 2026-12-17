package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

type Scope string

const (
	ScopeProject Scope = "project"

	ScopeUser Scope = "user"
)

func ParseScope(s string) (Scope, error) {
	switch Scope(strings.ToLower(strings.TrimSpace(s))) {
	case "", ScopeProject:
		return ScopeProject, nil
	case ScopeUser:
		return ScopeUser, nil
	default:
		return "", fmt.Errorf("invalid scope %q (want project or user)", s)
	}
}

type AddOptions struct {
	Name    string
	Command string
	Args    []string
	Env     map[string]string
	URL     string
	Scope   Scope
	Force   bool
}

type Mutation struct {
	Name   string       `json:"name"`
	Scope  Scope        `json:"scope"`
	Path   string       `json:"path"`
	Server ServerConfig `json:"server"`
}

type RemoveResult struct {
	Name    string `json:"name"`
	Scope   Scope  `json:"scope"`
	Path    string `json:"path"`
	Removed bool   `json:"removed"`
}

var ErrServerExists = errors.New("MCP server name already exists")

// AddManagedUserServer writes a user-owned server and rejects a name that any
// resolved source already defines.
func AddManagedUserServer(root, name string, server ServerConfig) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("MCP server name is required")
	}
	path, err := configPathForSource(root, SourceCreateCodeGen)
	if err != nil {
		return err
	}
	return withConfigLock(root, []string{path}, func() error {
		existing, _ := resolveRaw(root)
		if _, ok := existing[name]; ok {
			return ErrServerExists
		}
		doc, err := readConfigDocument(path)
		if err != nil {
			return err
		}
		if _, ok := doc.servers[name]; ok {
			return ErrServerExists
		}
		raw, err := json.Marshal(server)
		if err != nil {
			return err
		}
		doc.servers[name] = raw
		return writeConfigDocument(path, doc)
	})
}

func AddServer(root string, opt AddOptions) (Mutation, error) {
	name := strings.TrimSpace(opt.Name)
	if name == "" {
		return Mutation{}, errors.New("MCP server name is required")
	}
	scope, err := ParseScope(string(opt.Scope))
	if err != nil {
		return Mutation{}, err
	}
	server, err := serverFromOptions(opt)
	if err != nil {
		return Mutation{}, err
	}
	path, err := scopeConfigPath(root, scope)
	if err != nil {
		return Mutation{}, err
	}
	err = withConfigLock(root, []string{path}, func() error {
		doc, err := readConfigDocument(path)
		if err != nil {
			return err
		}
		if _, exists := doc.servers[name]; exists && !opt.Force {
			return fmt.Errorf("MCP server %q already exists in %s (use --force to replace it)", name, path)
		}
		raw, err := json.Marshal(server)
		if err != nil {
			return err
		}
		doc.servers[name] = raw
		return writeConfigDocument(path, doc)
	})
	if err != nil {
		return Mutation{}, err
	}
	return Mutation{Name: name, Scope: scope, Path: path, Server: server}, nil
}

func RemoveServer(root, name string, scope Scope) (RemoveResult, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return RemoveResult{}, errors.New("MCP server name is required")
	}
	scope, err := ParseScope(string(scope))
	if err != nil {
		return RemoveResult{}, err
	}
	path, err := scopeConfigPath(root, scope)
	if err != nil {
		return RemoveResult{}, err
	}
	err = withConfigLock(root, []string{path}, func() error {
		doc, err := readConfigDocument(path)
		if err != nil {
			return err
		}
		if _, exists := doc.servers[name]; !exists {
			return fmt.Errorf("unknown MCP server %q in %s", name, path)
		}
		delete(doc.servers, name)
		return writeConfigDocument(path, doc)
	})
	if err != nil {
		return RemoveResult{}, err
	}
	return RemoveResult{Name: name, Scope: scope, Path: path, Removed: true}, nil
}

func serverFromOptions(opt AddOptions) (ServerConfig, error) {
	command := strings.TrimSpace(opt.Command)
	url := strings.TrimSpace(opt.URL)
	switch {
	case command != "" && url != "":
		return ServerConfig{}, errors.New("--command and --url are mutually exclusive")
	case command == "" && url == "":
		return ServerConfig{}, errors.New("one of --command or --url is required")
	case url != "":
		if len(opt.Args) > 0 || len(opt.Env) > 0 {
			return ServerConfig{}, errors.New("--arg and --env require --command")
		}
		return ServerConfig{Type: "http", URL: url}, nil
	}
	for k := range opt.Env {
		if !validEnvKey(k) {
			return ServerConfig{}, fmt.Errorf("invalid environment variable name %q", k)
		}
	}
	return ServerConfig{
		Command: command,
		Args:    append([]string(nil), opt.Args...),
		Env:     cloneStrings(opt.Env),
	}, nil
}

func validEnvKey(name string) bool {
	if strings.TrimSpace(name) == "" {
		return false
	}
	return !strings.ContainsAny(name, "=\x00\r\n")
}

func scopeConfigPath(root string, scope Scope) (string, error) {
	switch scope {
	case ScopeProject:
		return configPath(root), nil
	case ScopeUser:
		return configPathForSource(root, SourceCreateCodeGen)
	default:
		return "", fmt.Errorf("invalid scope %q", scope)
	}
}

type configDocument struct {
	top     map[string]json.RawMessage
	servers map[string]json.RawMessage
}

func readConfigDocument(path string) (configDocument, error) {
	doc := configDocument{
		top:     map[string]json.RawMessage{},
		servers: map[string]json.RawMessage{},
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return doc, nil
		}
		return doc, err
	}
	if err := json.Unmarshal(data, &doc.top); err != nil {
		return doc, fmt.Errorf("invalid MCP config %s: %w", path, err)
	}
	if doc.top == nil {
		return doc, fmt.Errorf("invalid MCP config %s: want a JSON object", path)
	}
	raw, ok := doc.top["servers"]
	if !ok || len(raw) == 0 || string(raw) == "null" {
		return doc, nil
	}
	if err := json.Unmarshal(raw, &doc.servers); err != nil {
		return doc, fmt.Errorf("invalid servers object in %s: %w", path, err)
	}
	if doc.servers == nil {
		doc.servers = map[string]json.RawMessage{}
	}
	return doc, nil
}

func writeConfigDocument(path string, doc configDocument) error {
	servers, err := json.Marshal(doc.servers)
	if err != nil {
		return err
	}
	doc.top["servers"] = servers
	data, err := json.MarshalIndent(doc.top, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFileAtomic(path, data)
}
