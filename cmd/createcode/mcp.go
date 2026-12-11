package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/nemuio-o/createcode/internal/mcp"
)

type mcpAuthOptions struct {
	noBrowser bool
	code      string
	codeSet   bool
	clientID  string
	scopes    []string
}

// mcpCmd implements `createcode mcp <list|trust|untrust|enable|disable|add|remove|auth>`,
// the lifecycle/trust, persistence and OAuth surface for MCP extensions. Wire
// `case "mcp":` in main.go.
func mcpCmd(args []string) error {
	cwd, _ := os.Getwd()
	jsonOut := false
	authOpts := mcpAuthOptions{}
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		authMode := len(pos) > 0 && pos[0] == "auth"
		switch {
		case a == "--cwd":
			if i+1 >= len(args) {
				return fmt.Errorf("--cwd requires a value")
			}
			i++
			cwd = args[i]
		case strings.HasPrefix(a, "--cwd="):
			cwd = strings.TrimPrefix(a, "--cwd=")
		case a == "--json":
			jsonOut = true
		case authMode && a == "--no-browser":
			authOpts.noBrowser = true
		case authMode && a == "--code":
			authOpts.codeSet = true
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") && len(pos) >= 2 {
				i++
				authOpts.code = args[i]
			}
		case authMode && strings.HasPrefix(a, "--code="):
			authOpts.codeSet = true
			authOpts.code = strings.TrimPrefix(a, "--code=")
		case authMode && a == "--client-id":
			if i+1 >= len(args) {
				return fmt.Errorf("--client-id requires a value")
			}
			i++
			authOpts.clientID = args[i]
		case authMode && strings.HasPrefix(a, "--client-id="):
			authOpts.clientID = strings.TrimPrefix(a, "--client-id=")
		case authMode && a == "--scope":
			if i+1 >= len(args) {
				return fmt.Errorf("--scope requires a value")
			}
			i++
			authOpts.scopes = append(authOpts.scopes, splitMCPScopes(args[i])...)
		case authMode && strings.HasPrefix(a, "--scope="):
			authOpts.scopes = append(authOpts.scopes, splitMCPScopes(strings.TrimPrefix(a, "--scope="))...)
		case authMode && strings.HasPrefix(a, "-"):
			return fmt.Errorf("usage: createcode mcp <list|trust|untrust|enable|disable|add|remove|auth> [name] [--cwd DIR] [--json]")
		default:
			pos = append(pos, a)
		}
	}
	sub := ""
	if len(pos) > 0 {
		sub = pos[0]
	}
	switch sub {
	case "list":
		if len(pos) != 1 {
			return mcpUsage()
		}
		return mcpListCmd(cwd, jsonOut)
	case "trust", "untrust", "enable", "disable":
		if len(pos) != 2 {
			return fmt.Errorf("usage: createcode mcp %s <name> [--cwd DIR]", sub)
		}
		return mcpSetCmd(cwd, sub, pos[1])
	case "add":
		opt, err := parseMCPAddArgs(pos[1:])
		if err != nil {
			return err
		}
		return mcpAddCmd(cwd, opt, jsonOut)
	case "remove":
		name, scope, err := parseMCPRemoveArgs(pos[1:])
		if err != nil {
			return err
		}
		return mcpRemoveCmd(cwd, name, scope, jsonOut)
	case "auth":
		if len(pos) != 2 {
			return fmt.Errorf("usage: createcode mcp auth <name> [--cwd DIR] [--no-browser] [--code [CODE]] [--scope SCOPES] [--client-id ID]")
		}
		return mcpAuthCmd(cwd, pos[1], authOpts)
	default:
		return mcpUsage()
	}
}

func mcpUsage() error {
	return fmt.Errorf("usage: createcode mcp <list|trust|untrust|enable|disable|add|remove|auth> [name] [--cwd DIR] [--json]")
}

func parseMCPAddArgs(args []string) (mcp.AddOptions, error) {
	var opt mcp.AddOptions
	scopeSet := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--command":
			v, err := mcpFlagValue(args, &i, a)
			if err != nil {
				return opt, err
			}
			opt.Command = v
		case strings.HasPrefix(a, "--command="):
			opt.Command = strings.TrimPrefix(a, "--command=")
		case a == "--arg":
			v, err := mcpFlagValue(args, &i, a)
			if err != nil {
				return opt, err
			}
			opt.Args = append(opt.Args, v)
		case strings.HasPrefix(a, "--arg="):
			opt.Args = append(opt.Args, strings.TrimPrefix(a, "--arg="))
		case a == "--env":
			v, err := mcpFlagValue(args, &i, a)
			if err != nil {
				return opt, err
			}
			if err := addMCPEnv(&opt, v); err != nil {
				return opt, err
			}
		case strings.HasPrefix(a, "--env="):
			if err := addMCPEnv(&opt, strings.TrimPrefix(a, "--env=")); err != nil {
				return opt, err
			}
		case a == "--url":
			v, err := mcpFlagValue(args, &i, a)
			if err != nil {
				return opt, err
			}
			opt.URL = v
		case strings.HasPrefix(a, "--url="):
			opt.URL = strings.TrimPrefix(a, "--url=")
		case a == "--scope":
			v, err := mcpFlagValue(args, &i, a)
			if err != nil {
				return opt, err
			}
			scope, err := mcp.ParseScope(v)
			if err != nil {
				return opt, err
			}
			opt.Scope = scope
			scopeSet = true
		case strings.HasPrefix(a, "--scope="):
			scope, err := mcp.ParseScope(strings.TrimPrefix(a, "--scope="))
			if err != nil {
				return opt, err
			}
			opt.Scope = scope
			scopeSet = true
		case a == "--force":
			opt.Force = true
		case strings.HasPrefix(a, "-"):
			return opt, fmt.Errorf("unknown flag %q for mcp add", a)
		default:
			if opt.Name != "" {
				return opt, fmt.Errorf("unexpected argument %q", a)
			}
			opt.Name = a
		}
	}
	if opt.Name == "" {
		return opt, fmt.Errorf("usage: createcode mcp add <name> --command <cmd> [--arg A ...] [--env K=V ...] [--url U] [--scope project|user] [--force]")
	}
	if !scopeSet {
		opt.Scope = mcp.ScopeProject
	}
	return opt, nil
}

func parseMCPRemoveArgs(args []string) (string, mcp.Scope, error) {
	name := ""
	scope := mcp.ScopeProject
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--scope":
			v, err := mcpFlagValue(args, &i, a)
			if err != nil {
				return "", "", err
			}
			parsed, err := mcp.ParseScope(v)
			if err != nil {
				return "", "", err
			}
			scope = parsed
		case strings.HasPrefix(a, "--scope="):
			parsed, err := mcp.ParseScope(strings.TrimPrefix(a, "--scope="))
			if err != nil {
				return "", "", err
			}
			scope = parsed
		case strings.HasPrefix(a, "-"):
			return "", "", fmt.Errorf("unknown flag %q for mcp remove", a)
		default:
			if name != "" {
				return "", "", fmt.Errorf("unexpected argument %q", a)
			}
			name = a
		}
	}
	if name == "" {
		return "", "", fmt.Errorf("usage: createcode mcp remove <name> [--scope project|user]")
	}
	return name, scope, nil
}

func mcpFlagValue(args []string, i *int, flag string) (string, error) {
	if *i+1 >= len(args) {
		return "", fmt.Errorf("%s requires a value", flag)
	}
	*i = *i + 1
	return args[*i], nil
}

func addMCPEnv(opt *mcp.AddOptions, pair string) error {
	k, v, ok := strings.Cut(pair, "=")
	k = strings.TrimSpace(k)
	if !ok || k == "" {
		return fmt.Errorf("--env requires K=V, got %q", pair)
	}
	if opt.Env == nil {
		opt.Env = map[string]string{}
	}
	opt.Env[k] = v
	return nil
}

func mcpAddCmd(cwd string, opt mcp.AddOptions, jsonOut bool) error {
	res, err := mcp.AddServer(cwd, opt)
	if err != nil {
		return err
	}
	if jsonOut {
		b, err := json.MarshalIndent(res, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return nil
	}
	fmt.Printf("added MCP server %q to %s (%s)\n", res.Name, res.Path, res.Scope)
	return nil
}

func mcpRemoveCmd(cwd, name string, scope mcp.Scope, jsonOut bool) error {
	res, err := mcp.RemoveServer(cwd, name, scope)
	if err != nil {
		return err
	}
	if jsonOut {
		b, err := json.MarshalIndent(res, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return nil
	}
	fmt.Printf("removed MCP server %q from %s (%s)\n", res.Name, res.Path, res.Scope)
	return nil
}

func mcpListCmd(cwd string, jsonOut bool) error {
	entries := mcp.Inspect(cwd).Entries()
	if jsonOut {
		b, err := json.MarshalIndent(entries, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return nil
	}
	if len(entries) == 0 {
		fmt.Println("(no MCP servers configured)")
		return nil
	}
	for _, e := range entries {
		state := "untrusted"
		if e.Trusted {
			state = "trusted"
		}
		if !e.Enabled {
			state += ", disabled"
		}
		fmt.Printf("%s [%s]\n", e.Name, state)
	}
	return nil
}

func mcpSetCmd(cwd, sub, name string) error {
	entry, ok := mcp.Resolve(cwd).Config.Lookup(name)
	if !ok {
		return fmt.Errorf("unknown MCP server %q", name)
	}
	source := entry.Source
	var err error
	switch sub {
	case "trust":
		err = mcp.SetTrusted(cwd, source, name, true)
	case "untrust":
		err = mcp.SetTrusted(cwd, source, name, false)
	case "enable":
		err = mcp.SetEnabled(cwd, source, name, true)
	case "disable":
		err = mcp.SetEnabled(cwd, source, name, false)
	}
	if err != nil {
		return err
	}
	fmt.Printf("%s: %s\n", name, sub)
	return nil
}

func mcpAuthCmd(cwd, name string, opts mcpAuthOptions) error {
	entry, ok := mcp.Resolve(cwd).Config.Lookup(name)
	if !ok {
		return fmt.Errorf("unknown MCP server %q", name)
	}
	rawURL := strings.TrimSpace(entry.Config.URL)
	if rawURL == "" {
		return fmt.Errorf("MCP server %q is not an HTTP server; OAuth is only available for remote servers", name)
	}
	cfg := mcp.OAuthConfig{
		ServerName: name,
		Resource:   rawURL,
		ClientID:   strings.TrimSpace(opts.clientID),
		Scopes:     splitMCPScopes(strings.Join(opts.scopes, " ")),
	}
	if saved, err := mcp.LoadTokens(name); err == nil {
		if cfg.ClientID == "" {
			cfg.ClientID = saved.ClientID
		}
		if len(cfg.Scopes) == 0 && len(saved.GrantedScopes) > 0 {
			// Reuse what the server actually granted, otherwise a dropped scope
			// causes every subsequent login to ask for it again.
			cfg.Scopes = append([]string(nil), saved.GrantedScopes...)
		}
	}

	ctx := context.Background()
	if opts.codeSet && opts.code != "" {
		if pending, err := mcp.LoadPendingAuth(name); err == nil {
			return finishMCPAuth(ctx, name, pending, opts.code, "")
		}
	}

	flow, err := mcp.StartAuth(ctx, cfg)
	if err != nil {
		return err
	}
	defer flow.Close()

	fmt.Printf("Open this URL to authorize %s:\n%s\n", name, flow.URL())
	if !opts.noBrowser {
		if err := openMCPAuthURL(flow.URL()); err != nil {
			fmt.Fprintf(os.Stderr, "warning: could not open a browser: %v\n", err)
		}
	}

	if opts.codeSet {
		code := strings.TrimSpace(opts.code)
		if code == "" {
			fmt.Fprintln(os.Stderr, "Paste the authorization code from the callback URL:")
			code, err = readMCPAuthCode()
			if err != nil {
				return err
			}
		}
		tokens, err := flow.Complete(ctx, code, "")
		if err != nil {
			return err
		}
		return saveMCPAuthTokens(name, tokens)
	}

	fmt.Fprintln(os.Stderr, "Waiting for the browser redirect (5 minute timeout)...")
	code, scope, err := flow.Wait(ctx)
	if err != nil {
		return err
	}
	tokens, err := flow.Complete(ctx, code, scope)
	if err != nil {
		return err
	}
	return saveMCPAuthTokens(name, tokens)
}

func finishMCPAuth(ctx context.Context, name string, pending *mcp.PendingAuth, code, scope string) error {
	tokens, err := mcp.CompleteAuth(ctx, pending, code, scope)
	if err != nil {
		return err
	}
	return saveMCPAuthTokens(name, tokens)
}

func saveMCPAuthTokens(name string, tokens *mcp.OAuthTokens) error {
	if err := mcp.SaveTokens(name, tokens); err != nil {
		return err
	}
	for _, warning := range tokens.ScopeWarnings {
		fmt.Fprintf(os.Stderr, "warning: %s\n", warning)
	}
	fmt.Printf("authenticated %s\n", name)
	return nil
}

func readMCPAuthCode() (string, error) {
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	line = strings.TrimSpace(line)
	if err != nil && line == "" {
		return "", fmt.Errorf("read authorization code: %w", err)
	}
	if line == "" {
		return "", fmt.Errorf("authorization code is empty")
	}
	return line, nil
}

func splitMCPScopes(raw string) []string {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n'
	})
	seen := map[string]bool{}
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		if field == "" || seen[field] {
			continue
		}
		seen[field] = true
		out = append(out, field)
	}
	return out
}

func openMCPAuthURL(raw string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", raw)
	case "darwin":
		cmd = exec.Command("open", raw)
	default:
		cmd = exec.Command("xdg-open", raw)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
