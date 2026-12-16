package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/nemuio-o/createcode/internal/plugin"
)

const (
	repoFileMaxBytes int64 = 1 << 20
	repoMaxSetups          = 8
	repoMaxArgs            = 40
)

var (
	claudeAddRE = regexp.MustCompile("claude mcp add[ \t]+([^`\r\n]+)")
	lineJoinRE  = regexp.MustCompile(`\\\r?\n[ \t]*`)
	envPairRE   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	secretRE    = regexp.MustCompile(`(?i)token|key|secret|pass|auth|credential|cookie|header|dsn|connection|_ur[il]$`)
	// What a README writes where the reader's own value belongs.
	placeholderRE = regexp.MustCompile(`(?i)your|x{3,}|[<>]|\.\.\.|…|\*\*|\$\{|\{|paste|here|example|change-?me|placeholder|path/to|/users/|/home/|c:\\|^~|user(name)?:|[/@]localhost`)
)

// RepoSetups reads how to connect to the server of a GitHub repository: from
// its server.json, the file made for the MCP registry, and from the settings
// its README tells people to copy. Nothing of it runs. An empty list means that
// neither says it in a form that can be read.
func RepoSetups(rawRepo string) ([]RegistryServer, error) {
	owner, repo, display, err := plugin.ParseGitHubRepo(rawRepo)
	if err != nil {
		return nil, err
	}
	out := []RegistryServer{}
	seen := map[string]bool{}
	add := func(s RegistryServer) {
		key := s.URL + "\x00" + s.Command + "\x00" + strings.Join(s.Args, "\x00")
		if s.URL == "" && s.Command == "" || seen[key] || len(out) >= repoMaxSetups {
			return
		}
		seen[key] = true
		s.ID = fmt.Sprintf("%s#%d", display, len(out)+1)
		// What a repository says of its maker is not checked; its owner is.
		s.Publisher = owner + " on GitHub"
		s.Homepage = "https://github.com/" + display
		if s.Values == nil {
			s.Values = []RegistryValue{}
		}
		out = append(out, s)
	}
	data, err := plugin.ReadRepoFile(owner, repo, "server.json", repoFileMaxBytes)
	if err != nil && !errors.Is(err, plugin.ErrMarketplaceNotFound) {
		return nil, err
	}
	var entry registryEntry
	if err == nil && json.Unmarshal(data, &entry.Server) == nil {
		if s, ok := entry.offer(); ok {
			s.Source = "server.json"
			add(s)
		}
	}
	for _, name := range []string{"README.md", "readme.md", "Readme.md"} {
		data, err := plugin.ReadRepoFile(owner, repo, name, repoFileMaxBytes)
		if errors.Is(err, plugin.ErrMarketplaceNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, s := range readmeSetups(string(data)) {
			add(s)
		}
		break
	}
	return out, nil
}

// readmeServer is one entry of the settings MCP clients share.
type readmeServer struct {
	Type      string         `json:"type"`
	Command   string         `json:"command"`
	Args      []string       `json:"args"`
	Env       map[string]any `json:"env"`
	URL       string         `json:"url"`
	ServerURL string         `json:"serverUrl"`
	Headers   map[string]any `json:"headers"`
}

func readmeSetups(text string) []RegistryServer {
	var out []RegistryServer
	take := func(name string, s readmeServer) {
		if setup, ok := s.setup(name); ok {
			out = append(out, setup)
		}
	}
	for _, key := range []string{`"mcpServers"`, `"servers"`} {
		for rest := text; ; {
			_, after, ok := strings.Cut(rest, key)
			if !ok {
				break
			}
			rest = after
			var servers map[string]json.RawMessage
			if json.Unmarshal(looseObject(after), &servers) != nil {
				continue
			}
			names := make([]string, 0, len(servers))
			for name := range servers {
				names = append(names, name)
			}
			sort.Strings(names)
			for _, name := range names {
				var s readmeServer
				if json.Unmarshal(servers[name], &s) == nil {
					take(name, s)
				}
			}
		}
	}
	for _, match := range claudeAddRE.FindAllStringSubmatch(lineJoinRE.ReplaceAllString(text, " "), -1) {
		if name, s, ok := parseClaudeAdd(shellWords(match[1])); ok {
			take(name, s)
		}
	}
	return out
}

// looseObject gives the JSON object that follows a key, without the comments
// and trailing commas that READMEs add. Nil when there is none.
func looseObject(s string) []byte {
	s = strings.TrimLeft(s, " \t\r\n")
	s, ok := strings.CutPrefix(s, ":")
	s = strings.TrimLeft(s, " \t\r\n")
	if !ok || !strings.HasPrefix(s, "{") {
		return nil
	}
	var out []byte
	depth, quoted := 0, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quoted {
			out = append(out, c)
			if c == '\\' && i+1 < len(s) {
				i++
				out = append(out, s[i])
			} else if c == '"' {
				quoted = false
			}
			continue
		}
		switch {
		case c == '"':
			quoted = true
		case strings.HasPrefix(s[i:], "//"):
			end := strings.IndexByte(s[i:], '\n')
			if end < 0 {
				return nil
			}
			i += end
			continue
		case strings.HasPrefix(s[i:], "/*"):
			end := strings.Index(s[i:], "*/")
			if end < 0 {
				return nil
			}
			i += end + 1
			continue
		case c == '{' || c == '[':
			depth++
		case c == '}' || c == ']':
			depth--
			for len(out) > 0 && strings.IndexByte(" \t\r\n,", out[len(out)-1]) >= 0 {
				out = out[:len(out)-1]
			}
		}
		out = append(out, c)
		if depth == 0 {
			return out
		}
	}
	return nil
}

// shellWords splits one command line and stops where another command starts.
func shellWords(line string) []string {
	var out []string
	var word strings.Builder
	var quote rune
	open := false
	flush := func() {
		if open {
			out = append(out, word.String())
		}
		word.Reset()
		open = false
	}
	for _, r := range line {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				word.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, open = r, true
		case r == ' ' || r == '\t':
			flush()
		case r == '|' || r == ';' || r == '&' || r == '#' && !open:
			flush()
			return out
		default:
			word.WriteRune(r)
			open = true
		}
	}
	flush()
	return out
}

func parseClaudeAdd(words []string) (string, readmeServer, bool) {
	s := readmeServer{Env: map[string]any{}, Headers: map[string]any{}}
	var plain []string
	for i := 0; i < len(words); i++ {
		word := words[i]
		if word == "--" {
			plain = append(plain, words[i+1:]...)
			break
		}
		if len(plain) >= 2 && !strings.HasPrefix(plain[1], "https://") {
			// The command has begun without "--": the rest is its own.
			plain = append(plain, words[i:]...)
			break
		}
		option, value, joined := strings.Cut(word, "=")
		if !strings.HasPrefix(word, "-") {
			if envPairRE.MatchString(word) {
				s.Env[option] = value
			} else {
				plain = append(plain, word)
			}
			continue
		}
		if !joined {
			if i++; i >= len(words) {
				return "", s, false
			}
			value = words[i]
		}
		switch option {
		case "-e", "--env":
			name, v, _ := strings.Cut(value, "=")
			s.Env[name] = v
		case "-H", "--header":
			name, v, _ := strings.Cut(value, ":")
			s.Headers[strings.TrimSpace(name)] = strings.TrimSpace(v)
		case "-t", "--transport":
			s.Type = value
		case "-s", "--scope":
		default:
			return "", s, false
		}
	}
	if len(plain) < 2 {
		return "", s, false
	}
	if strings.HasPrefix(plain[1], "https://") {
		s.URL = plain[1]
	} else {
		s.Command, s.Args = plain[1], plain[2:]
	}
	return plain[0], s, true
}

// setup turns an entry into something that can be offered. Only programs that
// fetch a published package are: any other command needs an installation that a
// README describes in words.
func (s readmeServer) setup(name string) (RegistryServer, bool) {
	out := RegistryServer{Name: registryText(name), Source: "README"}
	if s.URL == "" {
		s.URL = s.ServerURL
	}
	command, args := s.Command, s.Args
	if base := strings.ToLower(command); (base == "cmd" || base == "cmd.exe") && len(args) >= 2 && strings.EqualFold(args[0], "/c") {
		command, args = args[1], args[2:]
	}
	if command == "npx" {
		// mcp-remote only passes an address on, which CreateCode does itself.
		rest := args
		for len(rest) > 0 && (rest[0] == "-y" || rest[0] == "--yes") {
			rest = rest[1:]
		}
		if len(rest) == 2 && (rest[0] == "mcp-remote" || strings.HasPrefix(rest[0], "mcp-remote@")) {
			s.URL = rest[1]
		}
	}
	if s.URL != "" {
		u, err := url.Parse(s.URL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" || len(s.URL) > 2048 || placeholderRE.MatchString(s.URL) {
			return out, false
		}
		// The older transport with its own event address is not supported.
		if strings.EqualFold(s.Type, "sse") || strings.HasSuffix(strings.TrimRight(u.Path, "/"), "/sse") {
			return out, false
		}
		values, ok := readmeValues(s.Headers)
		out.URL, out.Values = s.URL, values
		return out, ok
	}
	env := map[string]any{}
	for key, value := range s.Env {
		env[key] = value
	}
	args, ok := packageArgs(command, args, env)
	if !ok {
		return out, false
	}
	out.Command, out.Args = command, args
	for _, arg := range args {
		if placeholderRE.MatchString(arg) {
			out.Replace = append(out.Replace, arg)
		}
	}
	out.Values, ok = readmeValues(env)
	return out, ok
}

func packageArgs(command string, args []string, env map[string]any) ([]string, bool) {
	if len(args) == 0 || len(args) > repoMaxArgs {
		return nil, false
	}
	for _, arg := range args {
		if len(arg) > 1024 || strings.ContainsAny(arg, "\r\n\x00") {
			return nil, false
		}
	}
	switch command {
	case "uvx", "bunx":
		return args, true
	case "npx":
		for _, arg := range args {
			if !strings.HasPrefix(arg, "-") {
				break
			}
			// These hand a line to a shell.
			if arg == "-c" || strings.HasPrefix(arg, "--call") {
				return nil, false
			}
		}
		// Without it npx waits for an answer that nobody can give.
		if args[0] != "-y" && args[0] != "--yes" {
			args = append([]string{"-y"}, args...)
		}
		return args, true
	case "pipx":
		return args, args[0] == "run" && len(args) > 1
	case "docker":
		return dockerArgs(args, env)
	}
	return nil, false
}

// dockerArgs accepts only options that leave the container closed: a mounted
// folder, the host's network or more rights are never offered. Neither is an
// image without an owner: it is one the reader has to build first.
func dockerArgs(args []string, env map[string]any) ([]string, bool) {
	if args[0] != "run" {
		return nil, false
	}
	out := []string{"run"}
	for i := 1; i < len(args); i++ {
		option, value, joined := strings.Cut(args[i], "=")
		switch {
		case !strings.HasPrefix(args[i], "-"):
			return append(out, args[i:]...), ociImageRE.MatchString(args[i])
		case args[i] == "-i" || args[i] == "--interactive" || args[i] == "--rm" || args[i] == "--init":
			out = append(out, args[i])
		case option == "-e" || option == "--env":
			if !joined || option == "-e" {
				if i++; i >= len(args) {
					return nil, false
				}
				value = args[i]
			}
			name, fixed, given := strings.Cut(value, "=")
			if _, known := env[name]; !known {
				env[name] = ""
				if given {
					env[name] = fixed
				}
			}
			out = append(out, "-e", name)
		default:
			return nil, false
		}
	}
	return nil, false
}

// readmeValues lists what to enter. A secret is never filled in, whatever the
// README shows; another value is, unless it only stands for the reader's own.
func readmeValues(given map[string]any) ([]RegistryValue, bool) {
	names := make([]string, 0, len(given))
	for name := range given {
		names = append(names, name)
	}
	sort.Strings(names)
	inputs := make([]registryInput, 0, len(names))
	for _, name := range names {
		in := registryInput{Name: name, IsSecret: secretRE.MatchString(name)}
		value := strings.TrimSpace(fmt.Sprint(given[name]))
		switch {
		case in.IsSecret || value == "" || given[name] == nil:
		case placeholderRE.MatchString(value):
			in.Description = value
		default:
			in.Default = value
		}
		inputs = append(inputs, in)
	}
	return registryValues(inputs)
}
