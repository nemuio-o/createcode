package agent

import (
	"strings"
	"testing"
)

func TestClassifySize(t *testing.T) {
	cases := []struct {
		name   string
		prompt string
		want   Size
	}{
		{"empty", "", SizeSmall},
		{"short", "fix a typo in the readme", SizeSmall},
		{"short with newline", "add a test\nrun it", SizeSmall},
		{"medium by length", strings.Repeat("word ", 50), SizeMedium},
		{"small boundary", strings.Repeat("a", sizeSmallMaxLen), SizeSmall},
		{"medium just over small", strings.Repeat("a", sizeSmallMaxLen+1), SizeMedium},
		{"large by length", strings.Repeat("a", sizeLargeMinLen), SizeLarge},
		{"large by lines", strings.Repeat("step\n", sizeLargeMinLines), SizeLarge},
		{"large keyword short", "refactor the parser", SizeLarge},
		{"large japanese keyword", "複数ファイルを移行する", SizeLarge},
		{"medium one line long", strings.Repeat("abc ", 100), SizeMedium},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Classify(tc.prompt); got != tc.want {
				t.Fatalf("Classify(%q) = %q, want %q", tc.prompt, got, tc.want)
			}
		})
	}
}

func TestParseSize(t *testing.T) {
	ok := []struct {
		in   string
		want Size
	}{
		{"auto", SizeAuto},
		{"", SizeAuto},
		{"  SMALL ", SizeSmall},
		{"Medium", SizeMedium},
		{"med", SizeMedium},
		{"large", SizeLarge},
	}
	for _, tc := range ok {
		got, err := ParseSize(tc.in)
		if err != nil || got != tc.want {
			t.Fatalf("ParseSize(%q) = %q, %v; want %q, nil", tc.in, got, err, tc.want)
		}
	}
	if _, err := ParseSize("huge"); err == nil {
		t.Fatal("ParseSize(huge) = nil error, want error")
	}
}

func TestStrategyForFallback(t *testing.T) {
	if got := StrategyFor(Size("bogus")); got != DefaultStrategies[SizeMedium] {
		t.Fatalf("unknown size = %+v, want medium %+v", got, DefaultStrategies[SizeMedium])
	}
	if got := StrategyFor(SizeMedium); got.MaxSteps != defaultMaxSteps || got.Retries != 0 {
		t.Fatalf("medium = %+v, want maxSteps=%d retries=0", got, defaultMaxSteps)
	}
	if got := StrategyFor(SizeLarge); got.MaxSteps <= StrategyFor(SizeSmall).MaxSteps {
		t.Fatalf("large %+v not larger than small %+v", got, StrategyFor(SizeSmall))
	}
}

func TestResolveStrategy(t *testing.T) {
	if got := ResolveStrategy("fix a typo", SizeAuto); got.Size != SizeSmall {
		t.Fatalf("auto = %q, want small", got.Size)
	}
	if got := ResolveStrategy("fix a typo", ""); got.Size != SizeSmall {
		t.Fatalf("empty force = %q, want small", got.Size)
	}
	if got := ResolveStrategy("fix a typo", SizeLarge); got.Size != SizeLarge || got.MaxSteps != 60 {
		t.Fatalf("forced large = %+v", got)
	}
}

func TestApplyStrategy(t *testing.T) {
	a := New(nil, "base", "", nil, nil)

	a.ApplyStrategy(Strategy{})
	if a.maxSteps != defaultMaxSteps || a.retries != 0 || a.primary != "base" {
		t.Fatalf("zero strategy changed agent: maxSteps=%d retries=%d primary=%q", a.maxSteps, a.retries, a.primary)
	}

	a.ApplyStrategy(StrategyFor(SizeLarge))
	if a.maxSteps != 60 || a.retries != 1 {
		t.Fatalf("large: maxSteps=%d retries=%d, want 60/1", a.maxSteps, a.retries)
	}

	a.ApplyStrategy(Strategy{Size: SizeLarge, MaxSteps: 40, Retries: 2, Model: "big-model"})
	if a.maxSteps != 40 || a.retries != 2 || a.primary != "big-model" {
		t.Fatalf("apply = maxSteps %d retries %d primary %q", a.maxSteps, a.retries, a.primary)
	}
}
