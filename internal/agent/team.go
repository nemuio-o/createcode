package agent

import (
	"context"
	"fmt"
	"sync"
)

// TeamMember is one specialist in a team.
type TeamMember struct {
	Name   string
	System string
	Model  string
}

// Team is a named group of specialist agents that can work on one task in
// parallel. The zero value is invalid; use Validate.
type Team struct {
	Name    string
	Members []TeamMember
}

// Validate reports whether a team can run: at least one member, each with a
// non-empty unique name.
func (t Team) Validate() error {
	if len(t.Members) == 0 {
		return fmt.Errorf("team %q has no members", t.Name)
	}
	seen := make(map[string]bool, len(t.Members))
	for _, m := range t.Members {
		if m.Name == "" {
			return fmt.Errorf("team %q has a member with an empty name", t.Name)
		}
		if seen[m.Name] {
			return fmt.Errorf("team %q has a duplicate member %q", t.Name, m.Name)
		}
		seen[m.Name] = true
	}
	return nil
}

// MemberResult is one member's outcome. Err is set for that member only; a
// member failure never cancels the others.
type MemberResult struct {
	Member TeamMember
	Output string
	Err    error
}

// TeamMemberRunner runs one member on the shared prompt.
type TeamMemberRunner func(ctx context.Context, m TeamMember, prompt string) (string, error)

// RunTeam runs every member concurrently, at most maxConcurrency at a time
// (default 2), and returns results in team order. A cancelled context before a
// member starts yields that member's result with ctx's error; it is not an
// error of RunTeam itself.
func RunTeam(ctx context.Context, team Team, prompt string, run TeamMemberRunner, maxConcurrency int) ([]MemberResult, error) {
	if err := team.Validate(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	max := maxConcurrency
	if max <= 0 {
		max = 2
	}
	sem := make(chan struct{}, max)
	results := make([]MemberResult, len(team.Members))
	var wg sync.WaitGroup
	for i, m := range team.Members {
		i, m := i, m
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				results[i] = MemberResult{Member: m, Err: ctx.Err()}
				return
			}
			defer func() { <-sem }()
			if err := ctx.Err(); err != nil {
				results[i] = MemberResult{Member: m, Err: err}
				return
			}
			out, err := run(ctx, m, prompt)
			results[i] = MemberResult{Member: m, Output: out, Err: err}
		}()
	}
	wg.Wait()
	return results, nil
}

// TeamSummary counts how many members succeeded and failed.
func TeamSummary(results []MemberResult) (ok, failed int) {
	for _, r := range results {
		if r.Err != nil {
			failed++
		} else {
			ok++
		}
	}
	return ok, failed
}
