package server

import (
	"strings"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/config"
)

// defaultRunMode returns the execution mode for a new prompt or run. An
// explicit mode always wins. Without one, the folderModes setting selects the
// mode for the most specific folder that contains cwd, and Plan is the final
// fallback. Modes the agent cannot normalize are ignored so a bad setting never
// blocks a run.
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
