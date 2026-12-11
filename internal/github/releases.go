package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Release is bounded GitHub release metadata. Notes are populated only when a
// caller explicitly requests selected tags for a comparison view.
type Release struct {
	IsDraft       bool    `json:"isDraft"`
	IsPrerelease  bool    `json:"isPrerelease"`
	Name          string  `json:"name"`
	PublishedAt   string  `json:"publishedAt"`
	TagName       string  `json:"tagName"`
	Body          *string `json:"body,omitempty"`
	BodyTruncated *bool   `json:"bodyTruncated,omitempty"`
	URL           string  `json:"url,omitempty"`
}

// ReleaseListResponse is the bounded metadata returned to Home. Notes and
// release assets are intentionally excluded from this summary endpoint.
type ReleaseListResponse struct {
	Repo      string    `json:"repo"`
	Items     []Release `json:"items"`
	Limit     int       `json:"limit"`
	Truncated bool      `json:"truncated"`
}

var releaseRepoPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
var releaseTagPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/+%-]{0,127}$`)

const releaseNotesMaxChars = 8192

// ValidReleaseRepository accepts the owner/repository form understood by
// GitHub.com's release CLI. Hosts and path-like input are deliberately rejected.
func ValidReleaseRepository(repo string) bool { return releaseRepoPattern.MatchString(repo) }

// ValidateReleaseTags bounds and validates explicit release selections before
// any GitHub CLI call. Tags are arguments, never shell fragments.
func ValidateReleaseTags(tags []string) error {
	if len(tags) < 2 || len(tags) > 4 {
		return fmt.Errorf("select between 2 and 4 release tags")
	}
	seen := make(map[string]struct{}, len(tags))
	for _, tag := range tags {
		if !releaseTagPattern.MatchString(tag) || strings.Contains(tag, "..") || strings.HasSuffix(tag, ".") {
			return fmt.Errorf("invalid release tag")
		}
		if _, ok := seen[tag]; ok {
			return fmt.Errorf("release tags must be unique")
		}
		seen[tag] = struct{}{}
	}
	return nil
}

// RepositoryFromRemote accepts only GitHub.com HTTPS/SSH remotes. This keeps
// an arbitrary origin host from being silently interpreted as a github.com repo.
func RepositoryFromRemote(remote string) (string, bool) {
	remote = strings.TrimSpace(remote)
	var path string
	if strings.HasPrefix(remote, "git@") && !strings.Contains(remote, "://") {
		hostPath := strings.SplitN(remote, ":", 2)
		if len(hostPath) != 2 || !strings.EqualFold(strings.TrimPrefix(hostPath[0], "git@"), "github.com") {
			return "", false
		}
		path = hostPath[1]
	} else {
		parsed, err := url.Parse(remote)
		if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "ssh") || parsed.Port() != "" || !strings.EqualFold(parsed.Hostname(), "github.com") {
			return "", false
		}
		path = parsed.Path
	}
	path = strings.Trim(strings.TrimSuffix(path, ".git"), "/")
	if !ValidReleaseRepository(path) {
		return "", false
	}
	return path, true
}

// ReleaseList reads a bounded, newest-first window of published releases.
// It fetches one extra item to distinguish a complete result from a truncated
// sample while never returning more than 100 records.
func ReleaseList(ctx context.Context, r Runner, dir, repo string, limit int) ([]Release, bool, error) {
	if !ValidReleaseRepository(repo) {
		return nil, false, fmt.Errorf("invalid GitHub repository %q", repo)
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 100 {
		limit = 100
	}
	fields := "isDraft,isPrerelease,name,publishedAt,tagName"
	args := []string{"release", "list", "--exclude-drafts", "--order", "desc", "--json", fields, "--limit", strconv.Itoa(limit + 1), "--repo", repo}
	out, err := r(ctx, dir, "gh", args...)
	if err != nil {
		return nil, false, fmt.Errorf("gh release list: %s", strings.TrimSpace(string(out)))
	}
	var wire []struct {
		IsDraft      *bool   `json:"isDraft"`
		IsPrerelease *bool   `json:"isPrerelease"`
		Name         *string `json:"name"`
		PublishedAt  *string `json:"publishedAt"`
		TagName      *string `json:"tagName"`
	}
	if err := json.Unmarshal(out, &wire); err != nil {
		return nil, false, fmt.Errorf("parse gh release list output: %w", err)
	}
	if wire == nil {
		return nil, false, fmt.Errorf("parse gh release list output: expected an array")
	}
	releases := make([]Release, 0, len(wire))
	for i, item := range wire {
		if item.IsDraft == nil || item.IsPrerelease == nil || item.PublishedAt == nil || item.TagName == nil || strings.TrimSpace(*item.TagName) == "" || *item.IsDraft || strings.TrimSpace(*item.PublishedAt) == "" {
			return nil, false, fmt.Errorf("parse gh release list output: release %d has incomplete or draft metadata", i)
		}
		if _, err := time.Parse(time.RFC3339, *item.PublishedAt); err != nil {
			return nil, false, fmt.Errorf("parse gh release list output: release %d has invalid publishedAt", i)
		}
		name := ""
		if item.Name != nil {
			name = *item.Name
		}
		releases = append(releases, Release{IsDraft: *item.IsDraft, IsPrerelease: *item.IsPrerelease, Name: name, PublishedAt: *item.PublishedAt, TagName: *item.TagName})
	}
	truncated := len(releases) > limit
	if truncated {
		releases = releases[:limit]
	}
	return releases, truncated, nil
}

// ReleaseNotes reads full notes only for 2-4 explicitly selected tags. GitHub
// CLI truncates each body before it reaches the server response so a single
// unusually large release cannot make the Home payload unbounded.
func ReleaseNotes(ctx context.Context, r Runner, dir, repo string, tags []string) ([]Release, error) {
	if !ValidReleaseRepository(repo) {
		return nil, fmt.Errorf("invalid GitHub repository")
	}
	if err := ValidateReleaseTags(tags); err != nil {
		return nil, err
	}
	const jq = `{isDraft:.isDraft,isPrerelease:.isPrerelease,name:.name,publishedAt:.publishedAt,tagName:.tagName,body:((.body // "")[0:8192]),bodyTruncated:((.body // "")|length > 8192)}`
	releases := make([]Release, 0, len(tags))
	for _, tag := range tags {
		args := []string{"release", "view", tag, "--repo", repo, "--json", "isDraft,isPrerelease,name,publishedAt,tagName,body", "--jq", jq}
		out, err := r(ctx, dir, "gh", args...)
		if err != nil {
			return nil, fmt.Errorf("gh release view: %s", strings.TrimSpace(string(out)))
		}
		var item struct {
			IsDraft       *bool   `json:"isDraft"`
			IsPrerelease  *bool   `json:"isPrerelease"`
			Name          *string `json:"name"`
			PublishedAt   *string `json:"publishedAt"`
			TagName       *string `json:"tagName"`
			Body          *string `json:"body"`
			BodyTruncated *bool   `json:"bodyTruncated"`
		}
		if err := json.Unmarshal(out, &item); err != nil {
			return nil, fmt.Errorf("parse gh release view output: %w", err)
		}
		if item.IsDraft == nil || *item.IsDraft || item.IsPrerelease == nil || item.Name == nil || item.PublishedAt == nil ||
			item.TagName == nil || *item.TagName != tag || item.Body == nil || item.BodyTruncated == nil || len(*item.Body) > releaseNotesMaxChars*4 {
			return nil, fmt.Errorf("parse gh release view output: release %q has incomplete metadata", tag)
		}
		if _, err := time.Parse(time.RFC3339, *item.PublishedAt); err != nil {
			return nil, fmt.Errorf("parse gh release view output: release %q has invalid publishedAt", tag)
		}
		name := strings.TrimSpace(*item.Name)
		if name == "" {
			name = tag
		}
		body := *item.Body
		bodyTruncated := *item.BodyTruncated
		releases = append(releases, Release{
			IsDraft: false, IsPrerelease: *item.IsPrerelease, Name: name, PublishedAt: *item.PublishedAt,
			TagName: tag, Body: &body, BodyTruncated: &bodyTruncated,
			URL: "https://github.com/" + repo + "/releases/tag/" + url.PathEscape(tag),
		})
	}
	return releases, nil
}
