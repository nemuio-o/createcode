package main

import (
	"os"
	"strings"

	"github.com/nemuio-o/createcode/internal/agent"
)

func applyPromptStrategy(ag *agent.Agent, prompt string, budgetSteps int) {
	ag.ApplyStrategy(agent.ResolveStrategy(prompt, agent.SizeAuto))
	ag.SetMaxSteps(budgetSteps)
	if retries, configured := os.LookupEnv("CREATECODE_RETRIES"); configured && strings.TrimSpace(retries) != "" {
		ag.SetRetries(retriesFromEnv())
	}
}

func tryAcquireExecutionSlot(sem chan struct{}) (func(), bool) {
	if sem == nil {
		return func() {}, true
	}
	select {
	case sem <- struct{}{}:
		return func() { <-sem }, true
	default:
		return nil, false
	}
}
