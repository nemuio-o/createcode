// Package diagnostics collects read-only health information for the doctor
// command and the diagnostics HTTP endpoint. It never returns secret values:
// credential stores are reported by count and provider keys are masked.
package diagnostics

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Status is one check's outcome. Only "ok", "warn" and "fail" are valid.
type Status string

const (
	StatusOK   Status = "ok"
	StatusWarn Status = "warn"
	StatusFail Status = "fail"
)

// Version is the build identity reported with a Report.
type Version struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Date    string `json:"date"`
}

// Check is one diagnostic result.
type Check struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status Status `json:"status"`
	Detail string `json:"detail"`
	Remedy string `json:"remedy"`
}

// Report is the stable JSON document returned by the CLI and the HTTP API.
type Report struct {
	GeneratedAt time.Time `json:"generatedAt"`
	Version     Version   `json:"version"`
	Checks      []Check   `json:"checks"`
}

// Result is what a probe returns. A probe that cannot collect its check should
// return StatusWarn rather than StatusFail; "fail" means the check ran and found
// a real problem.
type Result struct {
	Status Status
	Detail string
	Remedy string
}

// Probe is one named diagnostic check.
type Probe struct {
	ID   string
	Name string
	Run  func(context.Context) Result
}

// Options controls collection. Zero values use the documented defaults.
type Options struct {
	CWD string
	// Version is reported verbatim.
	Version Version
	// Ports lists local ports to test-bind from this process (normally the
	// configured dev-server port). Other processes are never inspected.
	Ports []int
	// CheckTimeout bounds one check (default 5s).
	CheckTimeout time.Duration
	// TotalTimeout bounds the whole collection (default 20s).
	TotalTimeout time.Duration
}

const (
	// DefaultCheckTimeout is the per-check budget.
	DefaultCheckTimeout = 5 * time.Second
	// DefaultTotalTimeout is the whole-report budget.
	DefaultTotalTimeout = 20 * time.Second
)

func (o Options) normalized() Options {
	if strings.TrimSpace(o.CWD) == "" {
		o.CWD = "."
	}
	if o.CheckTimeout <= 0 {
		o.CheckTimeout = DefaultCheckTimeout
	}
	if o.TotalTimeout <= 0 {
		o.TotalTimeout = DefaultTotalTimeout
	}
	return o
}

// Collect runs every default probe with the per-check and overall timeouts.
func Collect(ctx context.Context, opts Options) Report {
	return CollectProbes(ctx, opts, DefaultProbes(opts))
}

// CollectProbes runs the given probes sequentially. When the overall deadline
// expires, the remaining probes are still represented as warn checks so the
// report shape and check list stay stable.
func CollectProbes(ctx context.Context, opts Options, probes []Probe) Report {
	opts = opts.normalized()
	report := Report{
		GeneratedAt: time.Now().UTC(),
		Version:     opts.Version,
		Checks:      make([]Check, 0, len(probes)),
	}
	ctx, cancel := context.WithTimeout(ctx, opts.TotalTimeout)
	defer cancel()

	for _, probe := range probes {
		if err := ctx.Err(); err != nil {
			report.Checks = append(report.Checks, Check{
				ID:     probe.ID,
				Name:   probe.Name,
				Status: StatusWarn,
				Detail: "not collected: overall collection timeout exceeded",
				Remedy: "re-run diagnostics; the environment is not responding",
			})
			continue
		}
		budget := opts.CheckTimeout
		if deadline, ok := ctx.Deadline(); ok {
			if remaining := time.Until(deadline); remaining < budget {
				budget = remaining
			}
		}
		if budget <= 0 {
			report.Checks = append(report.Checks, Check{
				ID:     probe.ID,
				Name:   probe.Name,
				Status: StatusWarn,
				Detail: "not collected: overall collection timeout exceeded",
				Remedy: "re-run diagnostics; the environment is not responding",
			})
			continue
		}
		res := runProbe(ctx, probe, budget)
		report.Checks = append(report.Checks, Check{
			ID:     probe.ID,
			Name:   probe.Name,
			Status: res.Status,
			Detail: res.Detail,
			Remedy: res.Remedy,
		})
	}
	return report
}

func runProbe(parent context.Context, probe Probe, budget time.Duration) Result {
	ctx, cancel := context.WithTimeout(parent, budget)
	defer cancel()

	ch := make(chan Result, 1)
	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				ch <- Result{
					Status: StatusWarn,
					Detail: fmt.Sprintf("check unavailable: %v", rec),
					Remedy: "report this diagnostic failure",
				}
			}
		}()
		ch <- probe.Run(ctx)
	}()

	select {
	case res := <-ch:
		return normalize(res)
	case <-ctx.Done():
		switch {
		case errors.Is(parent.Err(), context.DeadlineExceeded):
			return Result{
				Status: StatusWarn,
				Detail: "not collected: overall collection timeout exceeded",
				Remedy: "re-run diagnostics; the environment is not responding",
			}
		case parent.Err() != nil:
			return Result{
				Status: StatusWarn,
				Detail: "not collected: collection cancelled",
				Remedy: "re-run diagnostics",
			}
		case parentDeadlineReached(parent):
			return Result{
				Status: StatusWarn,
				Detail: "not collected: overall collection timeout exceeded",
				Remedy: "re-run diagnostics; the environment is not responding",
			}
		default:
			return Result{
				Status: StatusWarn,
				Detail: fmt.Sprintf("collection timed out after %s", budget.Round(time.Millisecond)),
				Remedy: "the check could not complete in time",
			}
		}
	}
}

func parentDeadlineReached(ctx context.Context) bool {
	deadline, ok := ctx.Deadline()
	return ok && !time.Now().Before(deadline)
}

func normalize(res Result) Result {
	switch res.Status {
	case StatusOK, StatusWarn, StatusFail:
		return res
	case "":
		res.Status = StatusWarn
		if res.Detail == "" {
			res.Detail = "check returned no result"
		}
		return res
	default:
		res.Status = StatusWarn
		if res.Detail == "" {
			res.Detail = "check returned an unknown status"
		}
		return res
	}
}

// FormatText renders a report for humans (?format=text and doctor default).
func FormatText(r Report) string {
	var b strings.Builder
	b.WriteString("createcode diagnostics\n")
	fmt.Fprintf(&b, "generated: %s\n", r.GeneratedAt.Format(time.RFC3339))
	version := r.Version.Version
	if version == "" {
		version = "unknown"
	}
	if r.Version.Commit != "" {
		version += " (" + r.Version.Commit + ")"
	}
	if r.Version.Date != "" {
		version += " " + r.Version.Date
	}
	fmt.Fprintf(&b, "version: %s\n", version)
	for _, c := range r.Checks {
		detail := c.Detail
		if detail == "" {
			detail = "(no detail)"
		}
		fmt.Fprintf(&b, "[%s] %s (%s): %s\n", c.Status, c.Name, c.ID, detail)
		if c.Remedy != "" {
			fmt.Fprintf(&b, "       remedy: %s\n", c.Remedy)
		}
	}
	return b.String()
}
