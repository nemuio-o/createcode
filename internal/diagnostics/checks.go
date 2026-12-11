package diagnostics

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/config"
)

const (
	diskWarnBelow  = 500 * 1024 * 1024
	logWarnAbove   = 50 * 1024 * 1024
	versionTimeout = 3 * time.Second
)

// DefaultProbes returns the built-in checks in report order.
func DefaultProbes(opts Options) []Probe {
	opts = opts.normalized()
	return []Probe{
		{ID: "config", Name: "Configuration files", Run: func(context.Context) Result { return configCheck(opts.CWD) }},
		{ID: "credentials", Name: "Credential store", Run: func(context.Context) Result { return credentialsCheck() }},
		{ID: "workspace", Name: "Workspace writability", Run: func(context.Context) Result { return workspaceCheck(opts.CWD) }},
		{ID: "git", Name: "Git", Run: func(ctx context.Context) Result { return toolVersion(ctx, "git", "--version") }},
		{ID: "go", Name: "Go toolchain", Run: func(ctx context.Context) Result { return toolVersion(ctx, "go", "version") }},
		{ID: "node", Name: "Node.js", Run: func(ctx context.Context) Result { return toolVersion(ctx, "node", "--version") }},
		{ID: "provider", Name: "Provider configuration", Run: func(context.Context) Result { return providerCheck(opts.CWD) }},
		{ID: "disk", Name: "Disk space", Run: func(context.Context) Result { return diskCheck(opts.CWD) }},
		{ID: "logs", Name: "Log size", Run: func(context.Context) Result { return logCheck(opts.CWD) }},
		{ID: "port", Name: "Port availability", Run: func(context.Context) Result { return portCheck(opts.Ports) }},
	}
}

func configCheck(cwd string) Result {
	paths := make([]string, 0, 2)
	if p := config.UserConfigPath(); p != "" {
		paths = append(paths, p)
	}
	if p := config.ProjectConfigPath(cwd); p != "" {
		paths = append(paths, p)
	}
	present := 0
	var problems []string
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			problems = append(problems, fmt.Sprintf("%s is not readable", filepath.Base(path)))
			continue
		}
		if info.IsDir() {
			problems = append(problems, fmt.Sprintf("%s is a directory", path))
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s is not readable", filepath.Base(path)))
			continue
		}
		_ = f.Close()
		present++
		if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
			problems = append(problems, fmt.Sprintf("%s is accessible by group/others (mode %04o)", filepath.Base(path), info.Mode().Perm()))
		}
	}
	if len(problems) > 0 {
		return Result{
			Status: StatusWarn,
			Detail: strings.Join(problems, "; "),
			Remedy: "make configuration files readable only by the current user (chmod 600)",
		}
	}
	if present == 0 {
		return Result{
			Status: StatusWarn,
			Detail: "no configuration files found; defaults are in use",
			Remedy: "run createcode init or create ~/.createcode/config",
		}
	}
	return Result{Status: StatusOK, Detail: fmt.Sprintf("%d configuration file(s) readable", present)}
}

func credentialsCheck() Result {
	path := config.SecretsPath()
	if path == "" {
		return Result{
			Status: StatusWarn,
			Detail: "the credential store location could not be resolved",
			Remedy: "set HOME or CREATECODE_USER_CONFIG",
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Result{
				Status: StatusWarn,
				Detail: "no credential store found",
				Remedy: "run createcode auth set to store an API key",
			}
		}
		return Result{
			Status: StatusWarn,
			Detail: "the credential store is not readable",
			Remedy: "check the permissions on ~/.createcode/secrets.json",
		}
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return Result{
			Status: StatusWarn,
			Detail: fmt.Sprintf("the credential store is accessible by group/others (mode %04o)", info.Mode().Perm()),
			Remedy: "chmod 600 ~/.createcode/secrets.json",
		}
	}
	store, err := config.LoadSecrets()
	if err != nil {
		return Result{
			Status: StatusWarn,
			Detail: "the credential store could not be read (values not shown)",
			Remedy: "fix or recreate ~/.createcode/secrets.json",
		}
	}
	status, statusErr := config.StatusOfSecretStore()
	if statusErr == nil && status.Locked {
		return Result{
			Status: StatusWarn,
			Detail: fmt.Sprintf("the credential store master key is unavailable (%s); %d credential(s) preserved but unreadable", status.Backend, status.Unreadable),
			Remedy: "unlock or restore the OS credential store that holds the CreateCode master key; stored credentials are kept until it is reachable",
		}
	}
	if len(store) == 0 {
		return Result{
			Status: StatusWarn,
			Detail: "the credential store is empty",
			Remedy: "run createcode auth set to store an API key",
		}
	}
	detail := fmt.Sprintf("%d credential(s) stored (values not shown)", len(store))
	if statusErr == nil && status.Backend != "" {
		detail += fmt.Sprintf("; master key in %s", status.Backend)
	}
	if statusErr == nil && status.Backend == "file" {
		// Informational only: containers and daemon-less Linux sessions use
		// the file fallback by design, so this is not a warning.
		detail += " (file fallback: no OS credential store was reachable when the store was created)"
	}
	return Result{
		Status: StatusOK,
		Detail: detail,
	}
}

func workspaceCheck(cwd string) Result {
	f, err := os.CreateTemp(cwd, ".createcode-diag-*")
	if err != nil {
		return Result{
			Status: StatusFail,
			Detail: "the workspace is not writable",
			Remedy: "check the workspace and parent directory permissions",
		}
	}
	name := f.Name()
	_ = f.Close()
	if err := os.Remove(name); err != nil {
		return Result{
			Status: StatusWarn,
			Detail: "the workspace is writable but a probe file could not be removed",
			Remedy: "remove leftover .createcode-diag-* files manually",
		}
	}
	return Result{Status: StatusOK, Detail: "the workspace is writable"}
}

func toolVersion(parent context.Context, name, arg string) Result {
	if _, err := exec.LookPath(name); err != nil {
		return Result{
			Status: StatusWarn,
			Detail: name + " was not found on PATH",
			Remedy: "install " + name + " and add it to PATH",
		}
	}
	ctx, cancel := context.WithTimeout(parent, versionTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, arg).Output()
	if err != nil {
		return Result{
			Status: StatusWarn,
			Detail: name + " is installed but its version could not be read",
			Remedy: "run " + name + " " + arg + " manually",
		}
	}
	line := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	if line == "" {
		line = name + " is installed"
	}
	return Result{Status: StatusOK, Detail: line}
}

func providerCheck(cwd string) Result {
	cfg := config.ResolveFor(cwd)
	if strings.TrimSpace(cfg.APIKey) == "" {
		return Result{
			Status: StatusWarn,
			Detail: "no provider API key is configured",
			Remedy: "run createcode auth set or set CREATECODE_API_KEY",
		}
	}
	model := cfg.Model
	if model == "" {
		model = "(default)"
	}
	return Result{
		Status: StatusOK,
		Detail: fmt.Sprintf("provider configured (model=%s, api_key=%s)", model, config.MaskSecret(cfg.APIKey)),
	}
}

func diskCheck(cwd string) Result {
	free, err := diskFree(cwd)
	if err != nil {
		return Result{
			Status: StatusWarn,
			Detail: "free disk space could not be determined",
			Remedy: "check that the workspace path is on a mounted volume",
		}
	}
	detail := humanBytes(free) + " free"
	if free < diskWarnBelow {
		return Result{
			Status: StatusWarn,
			Detail: detail + " (below 500 MB)",
			Remedy: "free disk space before running long agent sessions",
		}
	}
	return Result{Status: StatusOK, Detail: detail}
}

func logCheck(cwd string) Result {
	paths := []string{
		filepath.Join(cwd, ".createcode-devserver.log"),
		filepath.Join(cwd, ".createcode", "serve.log"),
	}
	var total int64
	found := 0
	var problems []string
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			if !os.IsNotExist(err) {
				problems = append(problems, fmt.Sprintf("%s is not readable", filepath.Base(path)))
			}
			continue
		}
		if info.IsDir() {
			continue
		}
		found++
		total += info.Size()
	}
	if len(problems) > 0 {
		return Result{
			Status: StatusWarn,
			Detail: strings.Join(problems, "; "),
			Remedy: "check the log file permissions",
		}
	}
	if found == 0 {
		return Result{Status: StatusOK, Detail: "no log files found"}
	}
	detail := fmt.Sprintf("%d log file(s), %s total", found, humanBytes(uint64(total)))
	if total > logWarnAbove {
		return Result{
			Status: StatusWarn,
			Detail: detail + " (above 50 MB)",
			Remedy: "rotate or remove old logs",
		}
	}
	return Result{Status: StatusOK, Detail: detail}
}

// portCheck binds an ephemeral loopback port and, optionally, the configured
// ports. It reports only what this process could observe; it never enumerates
// or signals other processes.
func portCheck(ports []int) Result {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return Result{
			Status: StatusWarn,
			Detail: "loopback TCP binding failed",
			Remedy: "check local firewall or socket permissions",
		}
	}
	probeAddr := listener.Addr().String()
	_ = listener.Close()

	unique := make([]int, 0, len(ports))
	seen := map[int]bool{}
	for _, p := range ports {
		if p <= 0 || p > 65535 || seen[p] {
			continue
		}
		seen[p] = true
		unique = append(unique, p)
	}
	if len(unique) == 0 {
		return Result{
			Status: StatusOK,
			Detail: "loopback TCP binding works (probe " + probeAddr + "); no configured port to check",
		}
	}
	var busy []string
	var available []string
	for _, p := range unique {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err != nil {
			busy = append(busy, fmt.Sprintf("%d", p))
			continue
		}
		_ = ln.Close()
		available = append(available, fmt.Sprintf("%d", p))
	}
	if len(busy) > 0 {
		return Result{
			Status: StatusWarn,
			Detail: "port(s) not available to this process: " + strings.Join(busy, ", "),
			Remedy: "stop the other process or configure a different dev port",
		}
	}
	return Result{
		Status: StatusOK,
		Detail: "configured port(s) available: " + strings.Join(available, ", "),
	}
}

func humanBytes(n uint64) string {
	const (
		ki = 1024
		mi = 1024 * ki
		gi = 1024 * mi
	)
	switch {
	case n >= gi:
		return fmt.Sprintf("%.1f GB", float64(n)/float64(gi))
	case n >= mi:
		return fmt.Sprintf("%.1f MB", float64(n)/float64(mi))
	case n >= ki:
		return fmt.Sprintf("%.1f KB", float64(n)/float64(ki))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
