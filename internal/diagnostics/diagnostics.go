package diagnostics

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

type Status string

const (
	StatusOK   Status = "ok"
	StatusWarn Status = "warn"
	StatusFail Status = "fail"
)

type Version struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Date    string `json:"date"`
}

type Check struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status Status `json:"status"`
	Detail string `json:"detail"`
	Remedy string `json:"remedy"`
}

type Report struct {
	GeneratedAt time.Time `json:"generatedAt"`
	Version     Version   `json:"version"`
	Checks      []Check   `json:"checks"`
}

type Result struct {
	Status Status
	Detail string
	Remedy string
}

type Probe struct {
	ID   string
	Name string
	Run  func(context.Context) Result
}

type Options struct {
	CWD string

	Version Version

	Ports []int

	CheckTimeout time.Duration

	TotalTimeout time.Duration
}

const (
	DefaultCheckTimeout = 5 * time.Second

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

func Collect(ctx context.Context, opts Options) Report {
	return CollectProbes(ctx, opts, DefaultProbes(opts))
}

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
