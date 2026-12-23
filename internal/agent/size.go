package agent

import (
	"fmt"
	"strings"
)

type Size string

const (
	SizeAuto   Size = "auto"
	SizeSmall  Size = "small"
	SizeMedium Size = "medium"
	SizeLarge  Size = "large"
)

type Strategy struct {
	Size     Size
	MaxSteps int
	Retries  int
	Model    string
}

const (
	sizeSmallMaxLen   = 160
	sizeLargeMinLen   = 800
	sizeLargeMinLines = 8
)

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

var DefaultStrategies = map[Size]Strategy{
	SizeSmall:  {Size: SizeSmall, MaxSteps: 8, Retries: 0},
	SizeMedium: {Size: SizeMedium, MaxSteps: defaultMaxSteps, Retries: 0},
	SizeLarge:  {Size: SizeLarge, MaxSteps: 60, Retries: 1},
}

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

func StrategyFor(size Size) Strategy {
	if s, ok := DefaultStrategies[size]; ok {
		return s
	}
	return DefaultStrategies[SizeMedium]
}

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

func ResolveStrategy(prompt string, force Size) Strategy {
	size := force
	if size == "" || size == SizeAuto {
		size = Classify(prompt)
	}
	return StrategyFor(size)
}

func (a *Agent) ApplyStrategy(s Strategy) {
	a.SetMaxSteps(s.MaxSteps)
	a.SetRetries(s.Retries)
	a.RetryTransient()
	a.SetPrimary(s.Model)
}

func (a *Agent) SetPrimary(model string) {
	if model != "" {
		a.primary = model
	}
}
