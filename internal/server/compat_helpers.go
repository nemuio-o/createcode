package server

import (
	"context"
	"net/url"
	"sort"
	"strings"

	"github.com/nemuio-o/createcode/internal/buildinfo"
	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/core"
	"github.com/nemuio-o/createcode/internal/diagnostics"
	"github.com/nemuio-o/createcode/internal/i18n"
	"github.com/nemuio-o/createcode/internal/search"
	"github.com/nemuio-o/createcode/internal/tool"
	"github.com/nemuio-o/createcode/internal/toolsconf"
)

var uiLang = i18n.DefaultLang

var version = buildinfo.Version

func sanitizeURL(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return "(none)"
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "(unparseable)"
	}
	if u.User != nil {
		u.User = url.User("redacted")
	}
	if u.RawQuery != "" {
		u.RawQuery = "redacted"
	}
	return u.String()
}

func runDueSchedulesWithCapacity(ctx context.Context, sem chan struct{}) (int, error) {
	release, ok := tryAcquireExecutionSlot(sem)
	if !ok {
		return 0, nil
	}
	defer release()
	return RunDueSchedules(ctx)
}

func retriesFromEnv() int {
	return config.RetriesFromEnv()
}

func truncateRunes(s string, n int) string {
	return core.TruncateRunes(s, n)
}

func configKeyPool(cfg config.Config) []string {
	if len(cfg.APIKeys) > 0 {
		return cfg.APIKeys
	}
	if strings.TrimSpace(cfg.APIKey) != "" {
		return []string{cfg.APIKey}
	}
	return nil
}

func currentDiagnosticsOptions(cwd string) diagnostics.Options {
	cfg := config.ResolveFor(cwd)
	var ports []int
	if cfg.DevPort > 0 {
		ports = []int{cfg.DevPort}
	}
	return diagnostics.Options{
		CWD:     cwd,
		Version: diagnostics.Version{Version: buildinfo.Version},
		Ports:   ports,
	}
}

func loadToolsConfig(cwd string) (toolsconf.Config, error) {
	cfg, err := toolsconf.Load(cwd)
	if err != nil {
		return toolsconf.Config{}, err
	}
	resolved, err := toolsconf.ResolveSecrets(cfg)
	if err != nil {
		return toolsconf.Config{}, err
	}
	if err := resolved.Validate(); err != nil {
		return toolsconf.Config{}, err
	}
	if err := checkSearchSelections(resolved); err != nil {
		return toolsconf.Config{}, err
	}
	return resolved, nil
}

func checkSearchSelections(cfg toolsconf.Config) error {
	agents := make([]string, 0, len(cfg.Agents))
	for name := range cfg.Agents {
		agents = append(agents, name)
	}
	sort.Strings(agents)
	for _, name := range append([]string{""}, agents...) {
		if _, err := search.FromToolsConfig(cfg, name); err != nil {
			return err
		}
	}
	return nil
}

func configuredTools(cfg toolsconf.Config) []tool.Tool {
	if len(cfg.Tools) == 0 {
		return nil
	}
	out := make([]tool.Tool, 0, len(cfg.Tools))
	for _, tc := range cfg.Tools {
		out = append(out, tool.NewHTTPTool(tc))
	}
	return out
}

func toolsSearchProvider(cfg toolsconf.Config, agentName, override string, disabled bool) (search.Provider, error) {
	if disabled {
		return nil, nil
	}
	if override != "" {
		return search.FromToolsConfig(toolsconf.Config{
			Version:   cfg.Version,
			Search:    toolsconf.SearchConfig{Provider: override},
			Providers: cfg.Providers,
		}, "")
	}
	p, err := search.FromToolsConfig(cfg, agentName)
	if err != nil {
		return nil, err
	}
	if p != nil {
		return p, nil
	}
	if envProvider, envErr := search.FromEnv(); envErr == nil {
		return envProvider, nil
	}
	return nil, nil
}
