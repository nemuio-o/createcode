// Package supportbundle builds the redacted diagnostic bundle shared by
// `createcode support-bundle` and GET /api/v1/support. It never includes
// conversation contents, file contents or secret values.
package supportbundle

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/buildinfo"
	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/github"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/session"
)

// File is one bundle file: a bare file name and its text content.
type File struct {
	Name    string
	Content string
}

// Collect gathers the diagnostic files for cwd.
func Collect(cwd string) ([]File, error) {
	cfg := config.ResolveFor(cwd)
	now := time.Now().Format(time.RFC3339)

	var versionTxt strings.Builder
	fmt.Fprintf(&versionTxt, "createcode %s\n", buildinfo.Version)
	fmt.Fprintf(&versionTxt, "go %s %s/%s\n", runtime.Version(), runtime.GOOS, runtime.GOARCH)

	var cfgTxt strings.Builder
	fmt.Fprintf(&cfgTxt, "base_url: %s\n", sanitizeURL(cfg.BaseURL))
	fmt.Fprintf(&cfgTxt, "model: %s\n", cfg.Model)
	profile := cfg.Profile
	if profile == "" {
		profile = "(none)"
	}
	fmt.Fprintf(&cfgTxt, "profile: %s\n", profile)
	fmt.Fprintf(&cfgTxt, "max_concurrency: %d\n", cfg.MaxConcurrency)
	fmt.Fprintf(&cfgTxt, "budget.tokens: %d\n", cfg.BudgetTokens)
	fmt.Fprintf(&cfgTxt, "budget.steps: %d\n", cfg.BudgetSteps)
	devCmd := "(none)"
	if strings.TrimSpace(cfg.DevCommand) != "" {
		devCmd = "(set)"
	}
	fmt.Fprintf(&cfgTxt, "dev.command: %s\n", devCmd)
	fmt.Fprintf(&cfgTxt, "dev.port: %d\n", cfg.DevPort)
	apiKey := "not set"
	if strings.TrimSpace(cfg.APIKey) != "" {
		apiKey = "set"
	}
	fmt.Fprintf(&cfgTxt, "api_key: %s\n", apiKey)
	userCfg := config.UserConfigPath()
	projCfg := config.ProjectConfigPath(cwd)
	fmt.Fprintf(&cfgTxt, "user_config: %s (%s)\n", userCfg, existsWord(userCfg))
	fmt.Fprintf(&cfgTxt, "project_config: %s (%s)\n", projCfg, existsWord(projCfg))
	env := config.ResolveEnvFor(cwd, cfg.Profile)
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Fprintf(&cfgTxt, "env keys (values omitted): %s\n", strings.Join(keys, ", "))

	var dbTxt strings.Builder
	if path, perr := session.DefaultPath(); perr != nil {
		fmt.Fprintf(&dbTxt, "path: (unavailable: %v)\n", perr)
	} else {
		fmt.Fprintf(&dbTxt, "path: %s\n", path)
		if _, serr := os.Stat(path); serr != nil {
			fmt.Fprintf(&dbTxt, "(not created yet)\n")
		} else if st, oerr := session.Open(path); oerr != nil {
			fmt.Fprintf(&dbTxt, "(open failed: %v)\n", oerr)
		} else {
			ctx := context.Background()
			if sessions, messages, cerr := st.Counts(ctx); cerr != nil {
				fmt.Fprintf(&dbTxt, "(counts failed: %v)\n", cerr)
			} else {
				fmt.Fprintf(&dbTxt, "sessions: %d\nmessages: %d\n", sessions, messages)
			}
			if rs, rerr := run.New(st.DB()); rerr != nil {
				fmt.Fprintf(&dbTxt, "runs: n/a\n")
			} else if runs, lerr := rs.ListRuns(ctx, 1000); lerr != nil {
				fmt.Fprintf(&dbTxt, "runs: n/a\n")
			} else if len(runs) >= 1000 {
				fmt.Fprintf(&dbTxt, "runs: >=1000\n")
			} else {
				fmt.Fprintf(&dbTxt, "runs: %d\n", len(runs))
			}
			st.Close()
		}
	}

	var envTxt strings.Builder
	abs := cwd
	if a, aerr := filepath.Abs(cwd); aerr == nil {
		abs = a
	}
	fmt.Fprintf(&envTxt, "cwd: %s\n", abs)
	fmt.Fprintf(&envTxt, "os: %s/%s\n", runtime.GOOS, runtime.GOARCH)
	fmt.Fprintf(&envTxt, "go: %s\n", runtime.Version())
	branch := "(not a git repo)"
	if b, berr := github.CurrentBranch(context.Background(), github.Exec, cwd); berr == nil && strings.TrimSpace(b) != "" {
		branch = b
	}
	fmt.Fprintf(&envTxt, "branch: %s\n", branch)

	readme := fmt.Sprintf(`CreateCode support bundle
Generated: %s

This bundle contains diagnostic metadata only:
- version and Go/runtime information
- resolved configuration with the API key redacted and environment variable values omitted
- database counts and environment information

It contains no conversation contents, no file contents, and no secret values.
`, now)

	return []File{
		{Name: "README.txt", Content: readme},
		{Name: "version.txt", Content: versionTxt.String()},
		{Name: "config.txt", Content: cfgTxt.String()},
		{Name: "database.txt", Content: dbTxt.String()},
		{Name: "environment.txt", Content: envTxt.String()},
	}, nil
}

func existsWord(path string) string {
	if path == "" {
		return "missing"
	}
	if _, err := os.Stat(path); err == nil {
		return "exists"
	}
	return "missing"
}

// sanitizeURL strips credentials and query string so a base_url like
// https://user:key@host/v1?token=... never leaks into a shared bundle.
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
