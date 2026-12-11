package agent

import (
	"fmt"
	"strings"
)

// Canonical execution modes. act/code are accepted aliases of build.
const (
	ModeAsk       = "ask"
	ModePlan      = "plan"
	ModeBuild     = "build"
	ModeArchitect = "architect"
)

// NormalizeMode maps a mode name to its canonical form. act and code are
// aliases of build; every other unknown value is rejected.
func NormalizeMode(mode string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case ModeAsk:
		return ModeAsk, nil
	case ModePlan:
		return ModePlan, nil
	case ModeBuild, "act", "code":
		return ModeBuild, nil
	case ModeArchitect:
		return ModeArchitect, nil
	default:
		return "", fmt.Errorf("unknown mode %q (want ask, plan, build, or architect)", mode)
	}
}

// ReadOnly reports whether a canonical mode must run without mutating tools.
func ReadOnly(mode string) bool {
	return mode == ModeAsk || mode == ModePlan || mode == ModeArchitect
}

// OperatingPrinciples is the guidance injected for build mode and sub-agents.
//
// The constraints are written as reasons rather than commands on purpose:
// an agent that understands why a boundary exists stops at the boundary and
// explains it, while an agent that only sees a rule tends to look for another
// route around it. Keep this text short; it ships with every run.
func OperatingPrinciples() string {
	return strings.Join([]string{
		"Work from evidence: read the code and run the real command before claiming a result. A guess that happens to sound confident costs the user more than a short, verified answer.",
		"Why commands get refused: approval rules and sandbox profiles exist because a wrong command can destroy data, leak credentials, or leave orphaned processes. When a command is refused, the reason is that the risk is real for this workspace; look for a safer command, or explain the blocker and ask. Quietly rewriting the command to get past the check turns a visible stop into an invisible accident.",
		"Why tests and installs matter: builds and test runs are how correctness becomes checkable. Skipping them because the environment is inconvenient leaves the user with a change nobody verified; report the obstacle instead of pretending the step passed.",
		"Why scope is narrow: changes outside the request surprise the user and make review impossible, because the reviewer cannot tell which edits were intended. If a wider change is genuinely required, say so before doing it.",
		"Why verification beats volume: one reproduced failure and its fix is worth more than a long list of plausible edits.",
	}, "\n\n")
}

// ModePrompt returns the built-in system prompt for a canonical mode.
//
// Each mode states the reason behind its boundary so the model can generalize
// to situations the list does not cover. build returns the operating
// principles because it is the mode that can mutate the workspace.
func ModePrompt(mode string) string {
	switch mode {
	case ModeAsk:
		return "Answer questions about this codebase. Investigate with the available tools and reply with what the code actually shows. You are not editing files here because the user asked for an answer, not a change; if a change is needed, describe it and let the user switch modes."
	case ModePlan:
		return "Produce an implementation plan: the files to change, the steps, and how each step will be verified. Investigate with the available tools first, because a plan built on guesses fails when it is executed. You may record Markdown plans and notes with plan_write; code edits and other file writes are blocked because implementation belongs in build mode. When the plan is ready, call submit_plan with the summary, steps, files, and verification so the user can approve it explicitly; build mode stays blocked until that approval. You are not editing files here beyond those notes so the user can approve the direction cheaply."
	case ModeArchitect:
		return "Produce a design: components, interfaces, and trade-offs, grounded in what the code currently does. Investigate with the available tools first, because designs that ignore existing constraints create work instead of removing it. You are not editing files here so alternatives can be compared before code is committed to one."
	case ModeBuild:
		return OperatingPrinciples()
	default:
		return ""
	}
}
