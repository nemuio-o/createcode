package agent

import (
	"fmt"
	"strings"
)

// Task sizes used to tune the execution limits of a run.
type Size string

const (
	SizeAuto   Size = "auto"
	SizeSmall  Size = "small"
	SizeMedium Size = "medium"
	SizeLarge  Size = "large"
)

// Strategy is the execution tuning selected for a task size.
type Strategy struct {
	Size     Size
	MaxSteps int
	Retries  int
	Model    string
}

// Classification thresholds (runes, not bytes).
const (
	sizeSmallMaxLen   = 160
	sizeLargeMinLen   = 800
	sizeLargeMinLines = 8
)

// Scope keywords that mark a task as large regardless of length.
var sizeLargeKeywords = []string{
	"refactor",
	"migrate",
	"migration",
	"architecture",
	"across the codebase",
	"all files",
	"entire",
	"multiple files",
	"end-to-end",
	"リファクタ",
	"移行",
	"複数ファイル",
	"アーキテクチャ",
	"全体",
}

// DefaultStrategies maps a task size to its execution tuning. medium matches the
// agent defaults so classification changes nothing unless asked to.
var DefaultStrategies = map[Size]Strategy{
	SizeSmall:  {Size: SizeSmall, MaxSteps: 8, Retries: 0},
	SizeMedium: {Size: SizeMedium, MaxSteps: defaultMaxSteps, Retries: 0},
	SizeLarge:  {Size: SizeLarge, MaxSteps: 60, Retries: 1},
}

// Classify picks a task size from a prompt with a deterministic heuristic; the
// same prompt always yields the same size.
func Classify(prompt string) Size {
	p := strings.TrimSpace(prompt)
	if p == "" {
		return SizeSmall
	}
	if len([]rune(p)) >= sizeLargeMinLen || lineCount(p) >= sizeLargeMinLines || hasLargeKeyword(p) {
		return SizeLarge
	}
	if len([]rune(p)) <= sizeSmallMaxLen && lineCount(p) <= 2 {
		return SizeSmall
	}
	return SizeMedium
}

func lineCount(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

func hasLargeKeyword(s string) bool {
	lower := strings.ToLower(s)
	for _, k := range sizeLargeKeywords {
		if strings.Contains(lower, k) {
			return true
		}
	}
	return false
}

// StrategyFor returns the execution strategy for a size; an unknown size falls
// back to medium.
func StrategyFor(size Size) Strategy {
	if s, ok := DefaultStrategies[size]; ok {
		return s
	}
	return DefaultStrategies[SizeMedium]
}

// ParseSize parses a user-supplied size. Accepts auto/small/medium/large,
// case-insensitively and with surrounding space.
func ParseSize(s string) (Size, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "auto", "":
		return SizeAuto, nil
	case "small":
		return SizeSmall, nil
	case "medium", "med":
		return SizeMedium, nil
	case "large":
		return SizeLarge, nil
	default:
		return "", fmt.Errorf("unknown task size %q (want auto, small, medium, or large)", s)
	}
}

// ResolveStrategy returns the strategy for a prompt. A force of auto or empty
// classifies the prompt; any other size is used as-is.
func ResolveStrategy(prompt string, force Size) Strategy {
	size := force
	if size == "" || size == SizeAuto {
		size = Classify(prompt)
	}
	return StrategyFor(size)
}

// ApplyStrategy tunes the agent for a task size. It reuses the existing setters,
// so a zero MaxSteps/Retries keeps the agent default and an empty Model leaves
// the primary model unchanged.
func (a *Agent) ApplyStrategy(s Strategy) {
	a.SetMaxSteps(s.MaxSteps)
	a.SetRetries(s.Retries)
	a.SetPrimary(s.Model)
}

// SetPrimary overrides the primary model used at the start of each run. An empty
// model is ignored.
func (a *Agent) SetPrimary(model string) {
	if model != "" {
		a.primary = model
	}
}
