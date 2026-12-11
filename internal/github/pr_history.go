package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// PRHistoryListResponse is a bounded, repository-scoped pull request history
// snapshot. Truncated means the GitHub CLI returned more than the requested
// limit, so historical counts must be presented as partial.
type PRHistoryListResponse struct {
	Repo      string `json:"repo"`
	Items     []PR   `json:"items"`
	Limit     int    `json:"limit"`
	Truncated bool   `json:"truncated"`
}

// PRHistoryList returns timestamped pull request state for one explicitly
// selected GitHub repository. It fetches one extra row to detect truncation.
func PRHistoryList(ctx context.Context, r Runner, dir, repo string, limit int) (PRHistoryListResponse, error) {
	repo = strings.TrimSpace(repo)
	if !ValidReleaseRepository(repo) {
		return PRHistoryListResponse{}, fmt.Errorf("invalid GitHub repository %q", repo)
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 100 {
		limit = 100
	}
	args := []string{"pr", "list", "--json", prListFields, "--limit", strconv.Itoa(limit + 1), "--repo", repo, "--state", "all"}
	out, err := r(ctx, dir, "gh", args...)
	if err != nil {
		return PRHistoryListResponse{}, fmt.Errorf("gh pr history: %s", strings.TrimSpace(string(out)))
	}
	var prs []PR
	if err := json.Unmarshal(out, &prs); err != nil {
		return PRHistoryListResponse{}, fmt.Errorf("parse gh pr history: %w", err)
	}
	if prs == nil {
		return PRHistoryListResponse{}, fmt.Errorf("parse gh pr history: expected an array")
	}
	seen := make(map[int]struct{}, len(prs))
	for i, pr := range prs {
		if pr.Number <= 0 || strings.TrimSpace(pr.Title) == "" || pr.CreatedAt == nil || pr.CreatedAt.IsZero() {
			return PRHistoryListResponse{}, fmt.Errorf("parse gh pr history: pull request %d has incomplete metadata", i)
		}
		parsedURL, err := url.Parse(pr.URL)
		if err != nil || parsedURL.Scheme != "https" || !strings.EqualFold(parsedURL.Host, "github.com") || parsedURL.User != nil || parsedURL.RawQuery != "" || parsedURL.Fragment != "" ||
			!strings.EqualFold(parsedURL.Path, fmt.Sprintf("/%s/pull/%d", repo, pr.Number)) {
			return PRHistoryListResponse{}, fmt.Errorf("parse gh pr history: pull request %d has an invalid repository URL", pr.Number)
		}
		if _, exists := seen[pr.Number]; exists {
			return PRHistoryListResponse{}, fmt.Errorf("parse gh pr history: duplicate pull request number %d", pr.Number)
		}
		seen[pr.Number] = struct{}{}
		switch strings.ToUpper(pr.State) {
		case "OPEN":
			if pr.ClosedAt != nil || pr.MergedAt != nil {
				return PRHistoryListResponse{}, fmt.Errorf("parse gh pr history: open pull request %d has closure metadata", pr.Number)
			}
		case "CLOSED":
			if pr.ClosedAt == nil || pr.MergedAt != nil {
				return PRHistoryListResponse{}, fmt.Errorf("parse gh pr history: closed pull request %d has incomplete metadata", pr.Number)
			}
		case "MERGED":
			if pr.ClosedAt == nil || pr.MergedAt == nil || pr.MergedAt.After(*pr.ClosedAt) {
				return PRHistoryListResponse{}, fmt.Errorf("parse gh pr history: merged pull request %d has incomplete metadata", pr.Number)
			}
		default:
			return PRHistoryListResponse{}, fmt.Errorf("parse gh pr history: pull request %d has unknown state", pr.Number)
		}
		if pr.ClosedAt != nil && pr.ClosedAt.Before(*pr.CreatedAt) {
			return PRHistoryListResponse{}, fmt.Errorf("parse gh pr history: pull request %d closes before it was created", pr.Number)
		}
		if pr.MergedAt != nil && pr.MergedAt.Before(*pr.CreatedAt) {
			return PRHistoryListResponse{}, fmt.Errorf("parse gh pr history: pull request %d merges before it was created", pr.Number)
		}
	}
	truncated := len(prs) > limit
	if truncated {
		prs = prs[:limit]
	}
	return PRHistoryListResponse{Repo: repo, Items: prs, Limit: limit, Truncated: truncated}, nil
}
