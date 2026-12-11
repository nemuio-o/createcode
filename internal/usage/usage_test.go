package usage

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/pricing"
	"github.com/nemuio-o/createcode/internal/session"
)

func TestBuildComputesCostAndKeepsUnknownSeparate(t *testing.T) {
	totals := session.UsageTotals{
		InputTokens:  1_000_000,
		OutputTokens: 500_000,
		Unknown:      2,
		Runs:         3,
		Models: []session.UsageModelTotals{
			{Model: "p/known", InputTokens: 1_000_000, OutputTokens: 500_000, Unknown: 2, Runs: 3},
		},
	}
	table := pricing.Table{"p/known": {Input: 0.15, Output: 0.60}}
	report := Build(totals, table, "/home/u/.createcode/pricing.json", nil, Options{Now: time.Unix(0, 0)})
	if report.InputTokens != 1_000_000 || report.OutputTokens != 500_000 || report.Unknown != 2 || report.Runs != 3 {
		t.Fatalf("report = %+v", report)
	}
	if report.Cost == nil || *report.Cost < 0.45-1e-9 || *report.Cost > 0.45+1e-9 {
		t.Fatalf("cost = %v, want 0.45", report.Cost)
	}
	if len(report.UnknownPricing) != 0 {
		t.Fatalf("unknown pricing = %v", report.UnknownPricing)
	}
	if report.PricingSource != "/home/u/.createcode/pricing.json" {
		t.Fatalf("pricing source = %q", report.PricingSource)
	}
}

func TestBuildUndefinedPricingYieldsNullCost(t *testing.T) {
	totals := session.UsageTotals{
		InputTokens:  10,
		OutputTokens: 20,
		Models: []session.UsageModelTotals{
			{Model: "p/unknown", InputTokens: 10, OutputTokens: 20},
			{Model: "p/known", InputTokens: 1, OutputTokens: 2},
		},
	}
	table := pricing.Table{"p/known": {Input: 1, Output: 2}}
	report := Build(totals, table, "pricing.json", nil, Options{})
	if report.Cost != nil {
		t.Fatalf("cost = %v, want nil when a model has no price", *report.Cost)
	}
	if len(report.UnknownPricing) != 1 || report.UnknownPricing[0] != "p/unknown" {
		t.Fatalf("unknown pricing = %v", report.UnknownPricing)
	}
	for _, m := range report.Models {
		if m.Model == "p/unknown" && m.Cost != nil {
			t.Fatalf("unknown model cost = %v, want nil", *m.Cost)
		}
	}
}

func TestBuildBrokenPricingIsReported(t *testing.T) {
	totals := session.UsageTotals{Models: []session.UsageModelTotals{{Model: "p/m", InputTokens: 1}}}
	report := Build(totals, pricing.Table{}, "/tmp/pricing.json", errors.New("invalid JSON"), Options{})
	if report.PricingError == "" {
		t.Fatal("PricingError is empty")
	}
	if report.PricingSource != "/tmp/pricing.json" {
		t.Fatalf("pricing source = %q", report.PricingSource)
	}
	if report.Cost != nil {
		t.Fatalf("cost = %v, want nil", *report.Cost)
	}
	if len(report.UnknownPricing) != 1 || report.UnknownPricing[0] != "p/m" {
		t.Fatalf("unknown pricing = %v", report.UnknownPricing)
	}
}

func TestReportJSONSchema(t *testing.T) {
	report := Build(session.UsageTotals{
		InputTokens:  1,
		OutputTokens: 2,
		Unknown:      3,
		Runs:         4,
		Models:       []session.UsageModelTotals{{Model: "p/m", InputTokens: 1, OutputTokens: 2, Unknown: 3, Runs: 4}},
	}, pricing.Table{}, "", nil, Options{Since: 1234, Now: time.UnixMilli(5678)})
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"since", "until", "input_tokens", "output_tokens", "unknown", "runs", "cost", "pricing_source", "unknown_pricing", "models"} {
		if _, ok := got[key]; !ok {
			t.Fatalf("JSON is missing %q: %s", key, raw)
		}
	}
	if got["cost"] != nil {
		t.Fatalf("cost = %v, want null for an unpriced model", got["cost"])
	}
	if got["unknown"] != float64(3) {
		t.Fatalf("unknown = %v, want 3 (separate from zero tokens)", got["unknown"])
	}
}
