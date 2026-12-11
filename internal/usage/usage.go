// Package usage turns stored token totals into a report with an optional cost
// estimate. Unknown usage stays a separate count and a model without a price
// yields a null cost (never a guessed value).
package usage

import (
	"context"
	"sort"
	"time"

	"github.com/nemuio-o/createcode/internal/pricing"
	"github.com/nemuio-o/createcode/internal/session"
)

// Options selects the usage window.
type Options struct {
	SessionID     string
	Subject       string // excludes temporary sessions owned by other API subjects
	SubjectScoped bool   // distinguishes an unauthenticated request from an empty subject
	Since         int64  // unix millis; 0 means all time
	Now           time.Time
}

// ModelReport is the usage and cost of one model.
type ModelReport struct {
	Model         string   `json:"model"`
	InputTokens   int64    `json:"input_tokens"`
	OutputTokens  int64    `json:"output_tokens"`
	Unknown       int64    `json:"unknown"`
	Runs          int64    `json:"runs"`
	Cost          *float64 `json:"cost"`
	PricingSource string   `json:"pricing_source"`
}

// Report is the aggregate usage snapshot returned by the CLI and API.
type Report struct {
	SessionID      string        `json:"session,omitempty"`
	Since          string        `json:"since,omitempty"`
	Until          string        `json:"until"`
	InputTokens    int64         `json:"input_tokens"`
	OutputTokens   int64         `json:"output_tokens"`
	Unknown        int64         `json:"unknown"`
	Runs           int64         `json:"runs"`
	Cost           *float64      `json:"cost"`
	PricingSource  string        `json:"pricing_source"`
	PricingError   string        `json:"pricing_error,omitempty"`
	UnknownPricing []string      `json:"unknown_pricing"`
	Models         []ModelReport `json:"models"`
}

// Collect reads the stored totals and the user pricing file and builds a
// report. A broken pricing file is reported in PricingError while usage itself
// is still returned.
func Collect(ctx context.Context, st *session.Store, opts Options) (Report, error) {
	var totals session.UsageTotals
	var err error
	if opts.SubjectScoped {
		totals, err = st.UsageTotalsForSubject(ctx, opts.SessionID, opts.Subject, opts.Since)
	} else {
		totals, err = st.UsageTotals(ctx, opts.SessionID, opts.Since)
	}
	if err != nil {
		return Report{}, err
	}
	table, source, pricingErr := pricing.LoadDefault()
	if opts.Now.IsZero() {
		opts.Now = time.Now()
	}
	return Build(totals, table, source, pricingErr, opts), nil
}

// DailyReport is the per-day usage snapshot used by the Home usage widget.
type DailyReport struct {
	Bucket         string     `json:"bucket"`
	RecordingSince string     `json:"recording_since"`
	Days           []DailyDay `json:"days"`
}

// DailyDay is the usage and estimated cost for one local day.
type DailyDay struct {
	Day           string   `json:"day"`
	InputTokens   int64    `json:"input_tokens"`
	OutputTokens  int64    `json:"output_tokens"`
	Unknown       int64    `json:"unknown"`
	Cost          *float64 `json:"cost"`
	PricingSource string   `json:"pricing_source"`
}

// CollectDaily builds the per-day report. Days before the first recorded day
// are omitted; days between that day and today are filled with zeroes. The
// window ends today and spans at most days days. SessionID and Since in opts
// do not apply to daily buckets.
func CollectDaily(ctx context.Context, st *session.Store, opts Options, days int, now time.Time) (DailyReport, error) {
	report := DailyReport{Bucket: "day", Days: []DailyDay{}}
	since, err := st.RecordingSince(ctx, opts.Subject, opts.SubjectScoped)
	if err != nil {
		return DailyReport{}, err
	}
	if since == "" {
		return report, nil
	}
	report.RecordingSince = since
	if now.IsZero() {
		now = time.Now()
	}
	today := now.Format("2006-01-02")
	windowStart := now.AddDate(0, 0, -(days - 1)).Format("2006-01-02")
	start := since
	if windowStart > start {
		start = windowStart
	}
	rows, err := st.DailyUsage(ctx, start, opts.Subject, opts.SubjectScoped)
	if err != nil {
		return DailyReport{}, err
	}
	byDay := map[string][]session.DailyUsageRow{}
	for _, row := range rows {
		byDay[row.Day] = append(byDay[row.Day], row)
	}
	table, source, pricingErr := pricing.LoadDefault()

	startDate, err := time.ParseInLocation("2006-01-02", start, now.Location())
	if err != nil {
		return DailyReport{}, err
	}
	for d := startDate; ; d = d.AddDate(0, 0, 1) {
		day := d.Format("2006-01-02")
		if day > today {
			break
		}
		point := DailyDay{Day: day, PricingSource: pricingSource(source, pricingErr)}
		var sum float64
		known := true
		for _, row := range byDay[day] {
			point.InputTokens += row.InputTokens
			point.OutputTokens += row.OutputTokens
			point.Unknown += row.Unknown
			cost := table.Estimate(row.Model, row.InputTokens, row.OutputTokens)
			if cost == nil {
				known = false
				continue
			}
			sum += *cost
		}
		if known {
			cost := sum
			point.Cost = &cost
		}
		report.Days = append(report.Days, point)
	}
	return report, nil
}

// pricingSource labels the price table or the reason it is unavailable, using
// the same rules as Build.
func pricingSource(source string, err error) string {
	switch {
	case err != nil:
		if source == "" {
			return "invalid"
		}
		return source
	case source == "":
		return "none"
	default:
		return source
	}
}

// Build combines stored totals with a loaded pricing table.
func Build(totals session.UsageTotals, table pricing.Table, source string, pricingErr error, opts Options) Report {
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	report := Report{
		SessionID:      opts.SessionID,
		Until:          now.UTC().Format(time.RFC3339),
		InputTokens:    totals.InputTokens,
		OutputTokens:   totals.OutputTokens,
		Unknown:        totals.Unknown,
		Runs:           totals.Runs,
		UnknownPricing: []string{},
		Models:         make([]ModelReport, 0, len(totals.Models)),
	}
	if opts.Since > 0 {
		report.Since = time.UnixMilli(opts.Since).UTC().Format(time.RFC3339)
	}
	switch {
	case pricingErr != nil:
		report.PricingSource = source
		if report.PricingSource == "" {
			report.PricingSource = "invalid"
		}
		report.PricingError = pricingErr.Error()
	case source == "":
		report.PricingSource = "none"
	default:
		report.PricingSource = source
	}

	var sum float64
	known := true
	for _, m := range totals.Models {
		model := ModelReport{
			Model:         m.Model,
			InputTokens:   m.InputTokens,
			OutputTokens:  m.OutputTokens,
			Unknown:       m.Unknown,
			Runs:          m.Runs,
			PricingSource: report.PricingSource,
		}
		cost := table.Estimate(m.Model, m.InputTokens, m.OutputTokens)
		if m.InputTokens+m.OutputTokens == 0 {
			zero := 0.0
			cost = &zero
		}
		if cost == nil {
			known = false
			model.PricingSource = "unknown_pricing"
			if m.InputTokens+m.OutputTokens > 0 || m.Unknown > 0 {
				report.UnknownPricing = append(report.UnknownPricing, m.Model)
			}
		} else {
			sum += *cost
		}
		model.Cost = cost
		report.Models = append(report.Models, model)
	}
	sort.Strings(report.UnknownPricing)
	if known {
		report.Cost = &sum
	}
	return report
}
