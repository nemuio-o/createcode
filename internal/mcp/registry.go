package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/nemuio-o/createcode/internal/plugin"
)

// RegistryBaseURL is the official MCP registry: the public list where makers
// register how to connect to their servers. A variable so tests can replace it.
var RegistryBaseURL = "https://registry.modelcontextprotocol.io"

const (
	registryMaxBytes    int64 = 8 << 20
	registryTimeout           = 20 * time.Second
	registryLimit             = 100
	registryShown             = 40
	registryCacheTime         = 10 * time.Minute
	registryCacheMax          = 100
	registryTextRunes         = 400
	registryOfficialKey       = "io.modelcontextprotocol.registry/official"
)

var (
	ErrRegistryUnreachable = errors.New("MCP registry unreachable")
	ErrRegistryBusy        = errors.New("MCP registry limit reached")
	ErrInvalidSearch       = errors.New("invalid search")
)

// RegistryValue is something the person has to enter before connecting.
type RegistryValue struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Required    bool   `json:"required"`
	Secret      bool   `json:"secret"`
	Default     string `json:"default,omitempty"`
}

// RegistryServer is one registered server with the one way to connect to it
// that CreateCode supports. Neither URL nor Command: it cannot be added here.
type RegistryServer struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Publisher is the part of the name the registry has checked: a domain, or
	// a GitHub account.
	Publisher string          `json:"publisher"`
	Version   string          `json:"version"`
	Homepage  string          `json:"homepage,omitempty"`
	URL       string          `json:"url,omitempty"`
	Command   string          `json:"command,omitempty"`
	Args      []string        `json:"args,omitempty"`
	Values    []RegistryValue `json:"values"`
	// Stars of its GitHub repository; absent when unknown.
	Stars *int `json:"stars,omitempty"`
	// Source is the file of a GitHub repository this was read from; empty for an
	// entry of the registry. Replace lists the arguments that only stand for the
	// reader's own value.
	Source  string   `json:"source,omitempty"`
	Replace []string `json:"replace,omitempty"`
}

type registryInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Value       string `json:"value"`
	Default     string `json:"default"`
	IsRequired  bool   `json:"isRequired"`
	IsSecret    bool   `json:"isSecret"`
}

type registryArgument struct {
	registryInput
	Type       string `json:"type"`
	IsRepeated bool   `json:"isRepeated"`
}

type registryEntry struct {
	Server struct {
		Name        string `json:"name"`
		Title       string `json:"title"`
		Description string `json:"description"`
		Version     string `json:"version"`
		WebsiteURL  string `json:"websiteUrl"`
		Repository  struct {
			URL string `json:"url"`
		} `json:"repository"`
		Remotes []struct {
			Type      string                     `json:"type"`
			URL       string                     `json:"url"`
			Headers   []registryInput            `json:"headers"`
			Variables map[string]json.RawMessage `json:"variables"`
		} `json:"remotes"`
		Packages []registryPackage `json:"packages"`
	} `json:"server"`
	Meta map[string]struct {
		Status string `json:"status"`
	} `json:"_meta"`
}

type registryPackage struct {
	RegistryType    string `json:"registryType"`
	RegistryBaseURL string `json:"registryBaseUrl"`
	Identifier      string `json:"identifier"`
	Version         string `json:"version"`
	Transport       struct {
		Type string `json:"type"`
	} `json:"transport"`
	RuntimeArguments     []registryArgument `json:"runtimeArguments"`
	PackageArguments     []registryArgument `json:"packageArguments"`
	EnvironmentVariables []registryInput    `json:"environmentVariables"`
}

type registryResult struct {
	at    time.Time
	items []RegistryServer
}

var (
	registryMu    sync.Mutex
	registryCache = map[string]registryResult{}

	registryClient = &http.Client{Timeout: registryTimeout, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}

	npmPackageRE  = regexp.MustCompile(`^(@[a-z0-9][a-z0-9._-]*/)?[a-z0-9][a-z0-9._-]*$`)
	pypiPackageRE = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]*[A-Za-z0-9])?$`)
	ociImageRE    = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*(:[0-9]+)?(/[a-z0-9][a-z0-9._-]*)+(:[A-Za-z0-9._-]+)?(@sha256:[a-f0-9]{64})?$`)
	versionRE     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.+_-]*$`)
)

// SearchRegistry finds servers whose entry has every word. Nothing but the
// longest word is sent: the registry itself only matches part of a name.
func SearchRegistry(query string) ([]RegistryServer, error) {
	if len(query) > 120 {
		return nil, fmt.Errorf("%w: at most 120 bytes", ErrInvalidSearch)
	}
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return nil, fmt.Errorf("%w: enter a word to look for", ErrInvalidSearch)
	}
	key := strings.Join(words, " ")
	registryMu.Lock()
	cached, hit := registryCache[key]
	registryMu.Unlock()
	if hit && time.Since(cached.at) < registryCacheTime {
		return cached.items, nil
	}
	longest := words[0]
	for _, word := range words[1:] {
		if len(word) > len(longest) {
			longest = word
		}
	}
	entries, err := fetchRegistry(longest)
	if err != nil {
		return nil, err
	}
	items := []RegistryServer{}
	for _, entry := range entries {
		s := entry.Server
		if status := entry.Meta[registryOfficialKey].Status; status != "" && status != "active" {
			continue
		}
		text := strings.ToLower(s.Name + " " + s.Title + " " + s.Description)
		matched := true
		for _, word := range words {
			matched = matched && strings.Contains(text, word)
		}
		if item, ok := entry.offer(); ok && matched {
			items = append(items, item)
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return registryRank(items[i], words) > registryRank(items[j], words) })
	items = items[:min(len(items), registryShown)]
	addStars(items)
	registryMu.Lock()
	if len(registryCache) >= registryCacheMax {
		clear(registryCache)
	}
	registryCache[key] = registryResult{at: time.Now(), items: items}
	registryMu.Unlock()
	return items, nil
}

// registryRank puts a service's own server first: the word is its domain. Then
// servers named so, and last those that cannot be added here.
func registryRank(s RegistryServer, words []string) int {
	rank := 0
	if s.URL != "" || s.Command != "" {
		rank += 4
	}
	owner, _, checked := strings.Cut(strings.ToLower(s.Publisher), ".")
	if account, ok := strings.CutSuffix(strings.ToLower(s.Publisher), " on github"); ok {
		owner, checked = account, true
	}
	if checked && len(words) == 1 && owner == words[0] {
		rank += 2
	}
	_, short, _ := strings.Cut(strings.ToLower(s.ID), "/")
	if short == strings.Join(words, "-") {
		rank++
	}
	return rank
}

// addStars is an extra: without GitHub's answer the results stay as they are.
func addStars(items []RegistryServer) {
	var repos []string
	for _, item := range items {
		if repo := githubRepo(item.Homepage); repo != "" && !slices.Contains(repos, repo) {
			repos = append(repos, repo)
		}
	}
	stars, err := plugin.RepoStars(repos)
	if err != nil {
		return
	}
	for i := range items {
		if n, ok := stars[githubRepo(items[i].Homepage)]; ok {
			items[i].Stars = &n
		}
	}
}

func githubRepo(link string) string {
	path, ok := strings.CutPrefix(strings.ToLower(link), "https://github.com/")
	parts := strings.Split(path, "/")
	if !ok || len(parts) < 2 || parts[1] == "" {
		return ""
	}
	return parts[0] + "/" + strings.TrimSuffix(parts[1], ".git")
}

func fetchRegistry(word string) ([]registryEntry, error) {
	query := url.Values{"search": {word}, "version": {"latest"}, "limit": {fmt.Sprint(registryLimit)}}
	resp, err := registryClient.Get(RegistryBaseURL + "/v0.1/servers?" + query.Encode())
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrRegistryUnreachable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, ErrRegistryBusy
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: unexpected status %d", ErrRegistryUnreachable, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, registryMaxBytes+1))
	if err != nil || int64(len(data)) > registryMaxBytes {
		return nil, fmt.Errorf("%w: unreadable answer", ErrRegistryUnreachable)
	}
	var doc struct {
		Servers []json.RawMessage `json:"servers"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%w: unreadable answer", ErrRegistryUnreachable)
	}
	out := make([]registryEntry, 0, len(doc.Servers))
	for _, raw := range doc.Servers {
		var entry registryEntry
		// One broken entry does not hide the others.
		if json.Unmarshal(raw, &entry) == nil {
			out = append(out, entry)
		}
	}
	return out, nil
}

func (e registryEntry) offer() (RegistryServer, bool) {
	s := e.Server
	space, short, ok := strings.Cut(s.Name, "/")
	if !ok || space == "" || short == "" {
		return RegistryServer{}, false
	}
	out := RegistryServer{ID: s.Name, Name: registryText(s.Title), Description: registryText(s.Description), Publisher: registryPublisher(space), Version: registryText(s.Version), Values: []RegistryValue{}}
	if out.Name == "" {
		out.Name = short
		if short == "mcp" || short == "mcp-server" || short == "server" {
			out.Name = out.Publisher
		}
	}
	for _, link := range []string{s.Repository.URL, s.WebsiteURL} {
		if u, err := url.Parse(link); err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil {
			out.Homepage = link
			break
		}
	}
	for _, remote := range s.Remotes {
		u, err := url.Parse(remote.URL)
		if remote.Type != "streamable-http" || len(remote.Variables) > 0 || strings.ContainsAny(remote.URL, "{}#") || err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			continue
		}
		if values, ok := registryValues(remote.Headers); ok {
			out.URL, out.Values = remote.URL, values
			return out, true
		}
	}
	for _, pkg := range s.Packages {
		if command, args, values, ok := pkg.command(); ok {
			out.Command, out.Args, out.Values = command, args, values
			return out, true
		}
	}
	return out, true
}

// command gives the usual command for a package, or false when it needs more
// than its name and settings. Options for the runtime itself are never taken:
// they could open the computer to a container.
func (p registryPackage) command() (string, []string, []RegistryValue, bool) {
	if p.Transport.Type != "stdio" || len(p.RuntimeArguments) > 0 && !onlyYes(p.RuntimeArguments) {
		return "", nil, nil, false
	}
	values, ok := registryValues(p.EnvironmentVariables)
	if !ok {
		return "", nil, nil, false
	}
	versioned := p.Version != "" && p.Version != "latest"
	if versioned && !versionRE.MatchString(p.Version) {
		return "", nil, nil, false
	}
	var command string
	var args []string
	base := strings.TrimRight(p.RegistryBaseURL, "/")
	switch p.RegistryType {
	case "npm":
		if !npmPackageRE.MatchString(p.Identifier) || base != "" && base != "https://registry.npmjs.org" {
			return "", nil, nil, false
		}
		name := p.Identifier
		if versioned {
			name += "@" + p.Version
		}
		command, args = "npx", []string{"-y", name}
	case "pypi":
		if !pypiPackageRE.MatchString(p.Identifier) || base != "" && base != "https://pypi.org" {
			return "", nil, nil, false
		}
		name := p.Identifier
		if versioned {
			name += "@" + p.Version
		}
		command, args = "uvx", []string{name}
	case "oci":
		image := p.Identifier
		if !ociImageRE.MatchString(image) {
			return "", nil, nil, false
		}
		command, args = "docker", []string{"run", "-i", "--rm"}
		for _, v := range values {
			args = append(args, "-e", v.Name)
		}
		args = append(args, image)
	default:
		return "", nil, nil, false
	}
	for _, a := range p.PackageArguments {
		value := a.Value
		if value == "" {
			value = a.Default
		}
		if strings.Contains(value, "{") {
			value = ""
		}
		switch {
		case value == "" && (a.IsRequired || a.Value != ""):
			return "", nil, nil, false
		case value == "" && a.Type != "named":
			continue
		case a.Type == "named" && a.Value == "" && a.Default == "":
			continue
		case a.Type == "named":
			args = append(args, a.Name, value)
		default:
			args = append(args, value)
		}
	}
	return command, args, values, true
}

func onlyYes(args []registryArgument) bool {
	for _, a := range args {
		if a.Name != "-y" && a.Name != "--yes" && a.Value != "-y" && a.Value != "--yes" {
			return false
		}
	}
	return true
}

// registryValues lists what to enter. A template around a secret, such as
// "Bearer {token}", is left to the form, which adds the usual one by itself.
func registryValues(inputs []registryInput) ([]RegistryValue, bool) {
	out := []RegistryValue{}
	for _, in := range inputs {
		if in.Name == "" || len(in.Name) > 64 || strings.ContainsAny(in.Name, "= \t\r\n\x00") || strings.HasPrefix(in.Name, "-") {
			return nil, false
		}
		v := RegistryValue{Name: in.Name, Description: registryText(in.Description), Required: in.IsRequired, Secret: in.IsSecret}
		if fixed := in.Value; fixed != "" && !strings.Contains(fixed, "{") {
			v.Default = fixed
		} else if fixed != "" {
			if prefix, _, _ := strings.Cut(fixed, "{"); in.Name != "Authorization" || prefix != "Bearer " {
				v.Description = strings.TrimSpace(v.Description + " (" + registryText(fixed) + ")")
			}
			v.Required = true
		} else {
			v.Default = in.Default
		}
		if len(v.Default) > registryTextRunes || strings.ContainsAny(v.Default, "\r\n\x00") {
			return nil, false
		}
		out = append(out, v)
	}
	return out, true
}

// registryPublisher turns the checked part of a name around: "com.notion"
// belongs to notion.com, "io.github.someone" to that GitHub account.
func registryPublisher(space string) string {
	if account, ok := strings.CutPrefix(space, "io.github."); ok {
		return account + " on GitHub"
	}
	parts := strings.Split(space, ".")
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return strings.Join(parts, ".")
}

func registryText(s string) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > registryTextRunes {
		return string(r[:registryTextRunes-1]) + "…"
	}
	return string(r)
}
