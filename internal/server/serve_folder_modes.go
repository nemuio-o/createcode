package server

import (
	"strings"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/config"
)

func defaultRunMode(cwd, explicit string) string {
	if strings.TrimSpace(explicit) != "" {
		return explicit
	}
	if configured := config.ModeForFolder(cwd); configured != "" {
		if normalized, err := agent.NormalizeMode(configured); err == nil {
			return normalized
		}
	}
	return agent.ModePlan
}
