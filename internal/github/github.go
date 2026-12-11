package github

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Runner runs an external command in dir and returns its combined output. It is
// a seam so callers can be tested without a live gh/git.
type Runner func(ctx context.Context, dir, name string, args ...string) ([]byte, error)

// Exec is the default Runner backed by os/exec.
func Exec(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	return buf.Bytes(), err
}

// Run is one CI run as reported by `gh run list --json`.
type Run struct {
	DatabaseID   int64  `json:"databaseId"`
	WorkflowName string `json:"workflowName"`
	Status       string `json:"status"`
	Conclusion   string `json:"conclusion"`
	HeadBranch   string `json:"headBranch"`
	HeadSha      string `json:"headSha"`
	DisplayTitle string `json:"displayTitle"`
	CreatedAt    string `json:"createdAt"`
	URL          string `json:"url"`
}

const runFields = "databaseId,workflowName,status,conclusion,headBranch,headSha,displayTitle,createdAt,url"

const (
	branchAPIPerPage  = 100
	maxRemoteBranches = 100
)

// RepositoryBranch is a branch snapshot returned by GitHub's list-branches
// endpoint. Protected is populated only from GitHub's explicit response.
type RepositoryBranch struct {
	Name         string `json:"name"`
	Commit       string `json:"commit"`
	LastCommitAt string `json:"lastCommitAt"`
	Subject      string `json:"subject"`
	Protected    bool   `json:"protected"`
}

// BranchSnapshot contains a bounded, paginated view of the selected GitHub
// repository's branches. Truncated means additional branches were not loaded.
type BranchSnapshot struct {
	Repository    string             `json:"repository"`
	DefaultBranch string             `json:"defaultBranch"`
	Items         []RepositoryBranch `json:"items"`
	Truncated     bool               `json:"truncated"`
}

// Branches returns the newest repository metadata exposed by GitHub without
// fetching or changing local refs. Protection reflects the branches endpoint's
// protected field, which includes branch protections and rulesets.
func Branches(ctx context.Context, r Runner, dir string, limit int) (BranchSnapshot, error) {
	if limit <= 0 || limit > maxRemoteBranches {
		limit = maxRemoteBranches
	}
	repoOut, err := r(ctx, dir, "gh", "repo", "view", "--json", "nameWithOwner,defaultBranchRef")
	if err != nil {
		return BranchSnapshot{}, fmt.Errorf("gh repo view: %s", strings.TrimSpace(string(repoOut)))
	}
	var repoInfo struct {
		NameWithOwner    string `json:"nameWithOwner"`
		DefaultBranchRef struct {
			Name string `json:"name"`
		} `json:"defaultBranchRef"`
	}
	if err := json.Unmarshal(repoOut, &repoInfo); err != nil {
		return BranchSnapshot{}, fmt.Errorf("parse gh repo view output: %w", err)
	}
	repo, err := ownerRepo(repoInfo.NameWithOwner)
	if err != nil {
		return BranchSnapshot{}, err
	}
	if strings.TrimSpace(repoInfo.DefaultBranchRef.Name) == "" {
		return BranchSnapshot{}, fmt.Errorf("GitHub repository default branch is unavailable")
	}

	snapshot := BranchSnapshot{Repository: repo, DefaultBranch: repoInfo.DefaultBranchRef.Name, Items: []RepositoryBranch{}}
	for pageNumber := 1; ; pageNumber++ {
		path := fmt.Sprintf("repos/%s/branches", repo)
		out, callErr := r(ctx, dir, "gh", "api", "--method", "GET", path, "-F", fmt.Sprintf("per_page=%d", branchAPIPerPage), "-F", fmt.Sprintf("page=%d", pageNumber))
		if callErr != nil {
			return BranchSnapshot{}, fmt.Errorf("gh api branches: %s", strings.TrimSpace(string(out)))
		}
		var page []struct {
			Name      string `json:"name"`
			Protected *bool  `json:"protected"`
			Commit    struct {
				SHA    string `json:"sha"`
				Commit struct {
					Committer struct {
						Date string `json:"date"`
					} `json:"committer"`
					Message string `json:"message"`
				} `json:"commit"`
			} `json:"commit"`
		}
		if err := json.Unmarshal(out, &page); err != nil {
			return BranchSnapshot{}, fmt.Errorf("parse GitHub branches page: %w", err)
		}
		for _, branch := range page {
			sha := strings.TrimSpace(branch.Commit.SHA)
			if strings.TrimSpace(branch.Name) == "" || branch.Protected == nil || (len(sha) != 40 && len(sha) != 64) {
				return BranchSnapshot{}, fmt.Errorf("GitHub branches page has incomplete branch metadata")
			}
			if _, err := time.Parse(time.RFC3339, branch.Commit.Commit.Committer.Date); err != nil {
				return BranchSnapshot{}, fmt.Errorf("GitHub branches page has invalid commit date")
			}
			items := strings.SplitN(branch.Commit.Commit.Message, "\n", 2)
			item := RepositoryBranch{
				Name: branch.Name, Commit: sha,
				LastCommitAt: branch.Commit.Commit.Committer.Date,
				Protected:    *branch.Protected,
			}
			if len(items) > 0 {
				item.Subject = strings.TrimSpace(items[0])
			}
			snapshot.Items = append(snapshot.Items, item)
		}
		if len(snapshot.Items) > limit {
			snapshot.Items = snapshot.Items[:limit]
			snapshot.Truncated = true
			break
		}
		if len(page) < branchAPIPerPage {
			break
		}
		if pageNumber >= 3 {
			snapshot.Truncated = true
			break
		}
	}
	return snapshot, nil
}

// Runs returns recent CI runs, optionally limited to a branch (empty = all
// branches). repo (owner/name) is passed to gh when non-empty; otherwise gh
// infers it from the current directory.
func Runs(ctx context.Context, r Runner, dir, repo, branch string, limit int) ([]Run, error) {
	if limit <= 0 {
		limit = 5
	}
	args := []string{"run", "list", "--json", runFields, "--limit", strconv.Itoa(limit)}
	if repo != "" {
		args = append(args, "--repo", repo)
	}
	if branch != "" {
		args = append(args, "--branch", branch)
	}
	out, err := r(ctx, dir, "gh", args...)
	if err != nil {
		return nil, fmt.Errorf("gh run list: %s", strings.TrimSpace(string(out)))
	}
	var runs []Run
	if err := json.Unmarshal(out, &runs); err != nil {
		return nil, fmt.Errorf("parse gh run list output: %w", err)
	}
	return runs, nil
}

// CurrentBranch returns the checked-out branch, or "" when HEAD is detached or
// the directory is not a git repository (both make git symbolic-ref fail). It
// does not treat these as errors.
func CurrentBranch(ctx context.Context, r Runner, dir string) (string, error) {
	out, err := r(ctx, dir, "git", "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return "", nil
	}
	return strings.TrimSpace(string(out)), nil
}

// Issue is one GitHub issue as reported by `gh issue list/view --json`.
type Issue struct {
	Number    int           `json:"number"`
	Title     string        `json:"title"`
	Body      string        `json:"body"`
	State     string        `json:"state"`
	URL       string        `json:"url"`
	Author    IssueAuthor   `json:"author"`
	Assignees []IssueAuthor `json:"assignees"`
	UpdatedAt string        `json:"updatedAt"`
	Labels    []IssueLabel  `json:"labels"`
}

type IssueAuthor struct {
	Login string `json:"login"`
}

type IssueLabel struct {
	Name string `json:"name"`
}

const issueFields = "number,title,body,state,url,author,assignees,updatedAt,labels"

// IssueView fetches a single issue by number.
func IssueView(ctx context.Context, r Runner, dir, repo string, number int) (Issue, error) {
	args := []string{"issue", "view", strconv.Itoa(number), "--json", issueFields}
	if repo != "" {
		args = append(args, "--repo", repo)
	}
	out, err := r(ctx, dir, "gh", args...)
	if err != nil {
		return Issue{}, fmt.Errorf("gh issue view: %s", strings.TrimSpace(string(out)))
	}
	var i Issue
	if err := json.Unmarshal(out, &i); err != nil {
		return Issue{}, fmt.Errorf("parse gh issue view output: %w", err)
	}
	return i, nil
}

// Issues lists issues, optionally filtered by state (empty = gh default).
func Issues(ctx context.Context, r Runner, dir, repo, state string, limit int) ([]Issue, error) {
	if limit <= 0 {
		limit = 20
	}
	args := []string{"issue", "list", "--json", issueFields, "--limit", strconv.Itoa(limit)}
	if repo != "" {
		args = append(args, "--repo", repo)
	}
	if state != "" {
		args = append(args, "--state", state)
	}
	out, err := r(ctx, dir, "gh", args...)
	if err != nil {
		return nil, fmt.Errorf("gh issue list: %s", strings.TrimSpace(string(out)))
	}
	var issues []Issue
	if err := json.Unmarshal(out, &issues); err != nil {
		return nil, fmt.Errorf("parse gh issue list output: %w", err)
	}
	return issues, nil
}

// Prompt renders the issue as a self-contained task prompt for the agent.
func (i Issue) Prompt() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Implement GitHub issue #%d: %s", i.Number, i.Title)
	if len(i.Labels) > 0 {
		names := make([]string, 0, len(i.Labels))
		for _, l := range i.Labels {
			if l.Name != "" {
				names = append(names, l.Name)
			}
		}
		if len(names) > 0 {
			fmt.Fprintf(&b, "\nLabels: %s", strings.Join(names, ", "))
		}
	}
	body := strings.TrimSpace(i.Body)
	if body != "" {
		fmt.Fprintf(&b, "\n\n%s", body)
	}
	if i.URL != "" {
		fmt.Fprintf(&b, "\n\nIssue: %s", i.URL)
	}
	return b.String()
}

// PR is one pull request as reported by `gh pr list --json`.
type PR struct {
	Number      int         `json:"number"`
	Title       string      `json:"title"`
	State       string      `json:"state"`
	URL         string      `json:"url"`
	HeadRefName string      `json:"headRefName"`
	BaseRefName string      `json:"baseRefName"`
	IsDraft     bool        `json:"isDraft"`
	Author      IssueAuthor `json:"author"`
	CreatedAt   *time.Time  `json:"createdAt,omitempty"`
	ClosedAt    *time.Time  `json:"closedAt,omitempty"`
	MergedAt    *time.Time  `json:"mergedAt,omitempty"`
}

// PRDetail adds the fields `gh pr view` reports beyond the list view.
type PRDetail struct {
	PR
	Body           string `json:"body"`
	Additions      int    `json:"additions"`
	Deletions      int    `json:"deletions"`
	ChangedFiles   int    `json:"changedFiles"`
	Mergeable      string `json:"mergeable"`
	ReviewDecision string `json:"reviewDecision"`
}

const prListFields = "number,title,state,url,headRefName,baseRefName,isDraft,author,createdAt,closedAt,mergedAt"

const prViewFields = prListFields + ",body,additions,deletions,changedFiles,mergeable,reviewDecision"

// PRList lists pull requests, optionally filtered by state (empty = gh default).
func PRList(ctx context.Context, r Runner, dir, repo, state string, limit int) ([]PR, error) {
	if limit <= 0 {
		limit = 20
	}
	args := []string{"pr", "list", "--json", prListFields, "--limit", strconv.Itoa(limit)}
	if repo != "" {
		args = append(args, "--repo", repo)
	}
	if state != "" {
		args = append(args, "--state", state)
	}
	out, err := r(ctx, dir, "gh", args...)
	if err != nil {
		return nil, fmt.Errorf("gh pr list: %s", strings.TrimSpace(string(out)))
	}
	var prs []PR
	if err := json.Unmarshal(out, &prs); err != nil {
		return nil, fmt.Errorf("parse gh pr list output: %w", err)
	}
	return prs, nil
}

// PRView fetches a single pull request by number.
func PRView(ctx context.Context, r Runner, dir, repo string, number int) (PRDetail, error) {
	args := []string{"pr", "view", strconv.Itoa(number), "--json", prViewFields}
	if repo != "" {
		args = append(args, "--repo", repo)
	}
	out, err := r(ctx, dir, "gh", args...)
	if err != nil {
		return PRDetail{}, fmt.Errorf("gh pr view: %s", strings.TrimSpace(string(out)))
	}
	var d PRDetail
	if err := json.Unmarshal(out, &d); err != nil {
		return PRDetail{}, fmt.Errorf("parse gh pr view output: %w", err)
	}
	return d, nil
}

// CreatePROptions are the inputs to `gh pr create`.
type CreatePROptions struct {
	Title string
	Body  string
	Base  string
	Head  string
	Repo  string
	Draft bool
	Fill  bool
}

// CreatePR creates a pull request and returns its URL. A title is required
// unless Fill is set (gh then derives it from the commits). An explicit title or
// body is still passed when Fill is set, since gh gives them precedence.
func CreatePR(ctx context.Context, r Runner, dir string, o CreatePROptions) (string, error) {
	args := []string{"pr", "create"}
	if strings.TrimSpace(o.Title) != "" {
		args = append(args, "--title", o.Title)
	} else if !o.Fill {
		return "", fmt.Errorf("pr title is required (or pass --fill)")
	}
	if o.Body != "" {
		args = append(args, "--body", o.Body)
	}
	if o.Fill {
		args = append(args, "--fill")
	}
	if o.Base != "" {
		args = append(args, "--base", o.Base)
	}
	if o.Head != "" {
		args = append(args, "--head", o.Head)
	}
	if o.Repo != "" {
		args = append(args, "--repo", o.Repo)
	}
	if o.Draft {
		args = append(args, "--draft")
	}
	out, err := r(ctx, dir, "gh", args...)
	if err != nil {
		return "", fmt.Errorf("gh pr create: %s", strings.TrimSpace(string(out)))
	}
	return extractURL(string(out)), nil
}

// extractURL returns the pull-request URL gh printed (gh prints it on its own
// line, sometimes after progress text). Lines containing "/pull/" are preferred.
func extractURL(out string) string {
	url := ""
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "http://") && !strings.HasPrefix(line, "https://") {
			continue
		}
		if url == "" || strings.Contains(line, "/pull/") {
			url = line
		}
	}
	return url
}

// PRDiff returns the unified diff of a pull request.
func PRDiff(ctx context.Context, r Runner, dir, repo string, number int) (string, error) {
	args := []string{"pr", "diff", strconv.Itoa(number)}
	if repo != "" {
		args = append(args, "--repo", repo)
	}
	out, err := r(ctx, dir, "gh", args...)
	if err != nil {
		return "", fmt.Errorf("gh pr diff: %s", strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

// ReviewPrompt renders a code-review task for the agent from a PR and its diff.
func ReviewPrompt(d PRDetail, diff string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Review pull request #%d: %s", d.Number, d.Title)
	if d.URL != "" {
		fmt.Fprintf(&b, "\n%s", d.URL)
	}
	fmt.Fprintf(&b, "\n%s→%s  +%d -%d  %d files", d.HeadRefName, d.BaseRefName, d.Additions, d.Deletions, d.ChangedFiles)
	if body := strings.TrimSpace(d.Body); body != "" {
		fmt.Fprintf(&b, "\n\nDescription:\n%s", body)
	}
	if s := strings.TrimSpace(diff); s != "" {
		fmt.Fprintf(&b, "\n\nDiff:\n%s", s)
		b.WriteString("\n\nReview the diff above and report concrete issues (bugs, security, style) with file:line references.")
	} else {
		b.WriteString("\n\nReview the pull request described above and report concrete issues (bugs, security, style) with file:line references.")
	}
	return b.String()
}

// ReviewComment is one inline pull-request review comment from the GitHub API.
type ReviewComment struct {
	ID        int64       `json:"id"`
	Path      string      `json:"path"`
	Line      int         `json:"line"`
	Body      string      `json:"body"`
	HTMLURL   string      `json:"html_url"`
	User      IssueAuthor `json:"user"`
	CreatedAt string      `json:"created_at"`
}

// ownerRepo validates an "owner/name" string.
func ownerRepo(s string) (string, error) {
	s = strings.TrimSpace(s)
	parts := strings.Split(s, "/")
	if len(parts) != 2 {
		return "", fmt.Errorf("invalid repo %q (expected owner/name)", s)
	}
	for _, p := range parts {
		if p == "" || p == "." || p == ".." || strings.ContainsAny(p, " \t") {
			return "", fmt.Errorf("invalid repo %q (expected owner/name)", s)
		}
	}
	return s, nil
}

// ReviewComments returns the inline review comments on a pull request. repo
// (owner/name) is required; when empty it is resolved from the current repo via
// `gh repo view`.
func ReviewComments(ctx context.Context, r Runner, dir, repo string, number int) ([]ReviewComment, error) {
	if number < 1 {
		return nil, fmt.Errorf("invalid pr number %d", number)
	}
	if repo == "" {
		out, err := r(ctx, dir, "gh", "repo", "view", "--json", "nameWithOwner")
		if err != nil {
			return nil, fmt.Errorf("gh repo view: %s", strings.TrimSpace(string(out)))
		}
		var v struct {
			NameWithOwner string `json:"nameWithOwner"`
		}
		if err := json.Unmarshal(out, &v); err != nil {
			return nil, fmt.Errorf("parse gh repo view output: %w", err)
		}
		repo = v.NameWithOwner
	}
	or, err := ownerRepo(repo)
	if err != nil {
		return nil, err
	}
	out, err := r(ctx, dir, "gh", "api", "--paginate", "--slurp", fmt.Sprintf("repos/%s/pulls/%d/comments", or, number))
	if err != nil {
		return nil, fmt.Errorf("gh api: %s", strings.TrimSpace(string(out)))
	}
	// --slurp wraps each page in an outer array; flatten. A single flat array is
	// also accepted (e.g. when gh collapses one page).
	var pages [][]ReviewComment
	if err := json.Unmarshal(out, &pages); err == nil {
		var cs []ReviewComment
		for _, p := range pages {
			cs = append(cs, p...)
		}
		return cs, nil
	}
	var cs []ReviewComment
	if err := json.Unmarshal(out, &cs); err != nil {
		return nil, fmt.Errorf("parse gh api output: %w", err)
	}
	return cs, nil
}

// FixPrompt renders a task that asks the agent to address each review comment.
func FixPrompt(d PRDetail, comments []ReviewComment) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Address the review feedback on pull request #%d: %s", d.Number, d.Title)
	if d.URL != "" {
		fmt.Fprintf(&b, "\n%s", d.URL)
	}
	if len(comments) == 0 {
		b.WriteString("\n\nNo review comments were found.")
		return b.String()
	}
	fmt.Fprintf(&b, "\n\n%d review comment(s):", len(comments))
	for i, c := range comments {
		loc := c.Path
		if c.Line > 0 {
			loc = fmt.Sprintf("%s:%d", c.Path, c.Line)
		}
		fmt.Fprintf(&b, "\n\n%d. %s", i+1, loc)
		if c.User.Login != "" {
			fmt.Fprintf(&b, " (by %s)", c.User.Login)
		}
		if body := strings.TrimSpace(c.Body); body != "" {
			fmt.Fprintf(&b, "\n%s", body)
		}
	}
	b.WriteString("\n\nApply fixes for each comment, then summarize what changed.")
	return b.String()
}
