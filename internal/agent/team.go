package agent

import (
	"context"
	"fmt"
	"sync"
)

type TeamMember struct {
	Name   string
	System string
	Model  string
}

type Team struct {
	Name    string
	Members []TeamMember
}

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

type MemberResult struct {
	Member TeamMember
	Output string
	Err    error
}

type TeamMemberRunner func(ctx context.Context, m TeamMember, prompt string) (string, error)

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
