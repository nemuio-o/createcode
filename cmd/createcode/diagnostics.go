package main

import (
	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/diagnostics"
)

// currentDiagnosticsOptions builds the shared options for the CLI and the HTTP
// endpoint: build identity plus the configured dev port, if any.
func currentDiagnosticsOptions(cwd string) diagnostics.Options {
	cfg := config.ResolveFor(cwd)
	var ports []int
	if cfg.DevPort > 0 {
		ports = []int{cfg.DevPort}
	}
	return diagnostics.Options{
		CWD:     cwd,
		Version: diagnostics.Version{Version: buildVersion, Commit: buildCommit, Date: buildDate},
		Ports:   ports,
	}
}
