package github

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestRunsPassesBranchRepoAndParses(t *testing.T) {
	var gotArgs []string
	r := func(_ context.Context, _ string, name string, args ...string) ([]byte, error) {
		if name != "gh" {
			t.Fatalf("expected gh, got %q", name)
		}
		gotArgs = args
		return []byte(`[{"databaseId":42,"workflowName":"ci","status":"completed","conclusion":"success","headBranch":"main","headSha":"abcdef1234567890","displayTitle":"feat: x","createdAt":"2026-10-12T00:00:00Z","url":"https://example/run/42"}]`), nil
	}
	runs, err := Runs(context.Background(), r, "dir", "o/r", "main", 1)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(gotArgs, " ")
	for _, want := range []string{"run list", "--json", "--limit 1", "--repo o/r", "--branch main"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("args %q missing %q", joined, want)
		}
	}
	// Every field the struct decodes must be requested from gh.
	for _, field := range strings.Split(runFields, ",") {
		if !strings.Contains(joined, field) {
			t.Fatalf("args %q missing json field %q", joined, field)
		}
	}
	if len(runs) != 1 || runs[0].DatabaseID != 42 || runs[0].Conclusion != "success" || runs[0].WorkflowName != "ci" {
		t.Fatalf("runs = %+v", runs)
	}
}

func TestRunsLimitDefaultAndNoBranch(t *testing.T) {
	var gotArgs []string
	r := func(_ context.Context, _ string, _ string, args ...string) ([]byte, error) {
		gotArgs = args
		return []byte("[]"), nil
	}
	if _, err := Runs(context.Background(), r, "", "", "", 0); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(gotArgs, " ")
	if !strings.Contains(joined, "--limit 5") {
		t.Fatalf("default limit not applied: %q", joined)
	}
	if strings.Contains(joined, "--branch") || strings.Contains(joined, "--repo") {
		t.Fatalf("empty branch/repo must be omitted: %q", joined)
	}
}

func TestRunsSurfacesGhError(t *testing.T) {
	r := func(_ context.Context, _ string, _ string, _ ...string) ([]byte, error) {
		return []byte("gh: not authenticated"), errors.New("exit status 1")
	}
	_, err := Runs(context.Background(), r, "", "", "main", 3)
	if err == nil || !strings.Contains(err.Error(), "not authenticated") {
		t.Fatalf("err = %v, want gh output included", err)
	}
}

func TestRunsBadJSON(t *testing.T) {
	r := func(_ context.Context, _ string, _ string, _ ...string) ([]byte, error) {
		return []byte("not json"), nil
	}
	if _, err := Runs(context.Background(), r, "", "", "", 1); err == nil {
		t.Fatal("expected a parse error")
	}
}

func TestCurrentBranch(t *testing.T) {
	ok := func(_ context.Context, _ string, name string, _ ...string) ([]byte, error) {
		if name != "git" {
			t.Fatalf("expected git, got %q", name)
		}
		return []byte("review/createcode-current\n"), nil
	}
	if b, err := CurrentBranch(context.Background(), ok, ""); err != nil || b != "review/createcode-current" {
		t.Fatalf("branch = %q, err = %v", b, err)
	}
	detached := func(_ context.Context, _ string, _ string, _ ...string) ([]byte, error) {
		return []byte(""), errors.New("exit status 1")
	}
	if b, err := CurrentBranch(context.Background(), detached, ""); err != nil || b != "" {
		t.Fatalf("detached branch = %q, err = %v, want empty/nil", b, err)
	}
}

func TestIssueViewArgsAndParse(t *testing.T) {
	var gotArgs []string
	r := func(_ context.Context, _ string, name string, args ...string) ([]byte, error) {
		if name != "gh" {
			t.Fatalf("expected gh, got %q", name)
		}
		gotArgs = args
		return []byte(`{"number":7,"title":"Bug","body":"steps","state":"OPEN","url":"https://example/7","author":{"login":"x"},"assignees":[{"login":"alice"}],"updatedAt":"2026-11-02T00:00:00Z","labels":[{"name":"bug"},{"name":"p1"}]}`), nil
	}
	iss, err := IssueView(context.Background(), r, "dir", "o/r", 7)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(gotArgs, " ")
	for _, want := range []string{"issue view", " 7", "--json", "--repo o/r"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("args %q missing %q", joined, want)
		}
	}
	for _, field := range []string{"number", "title", "body", "state", "url", "author", "assignees", "updatedAt", "labels"} {
		if !strings.Contains(joined, field) {
			t.Fatalf("args %q missing json field %q", joined, field)
		}
	}
	if iss.Number != 7 || iss.Title != "Bug" || iss.Author.Login != "x" || len(iss.Labels) != 2 ||
		iss.URL != "https://example/7" || iss.State != "OPEN" || iss.Body != "steps" ||
		iss.UpdatedAt != "2026-11-02T00:00:00Z" || len(iss.Assignees) != 1 || iss.Assignees[0].Login != "alice" {
		t.Fatalf("issue = %+v", iss)
	}
}

func TestIssuesArgs(t *testing.T) {
	var gotArgs []string
	r := func(_ context.Context, _ string, _ string, args ...string) ([]byte, error) {
		gotArgs = args
		return []byte("[]"), nil
	}
	if _, err := Issues(context.Background(), r, "", "o/r", "closed", 3); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(gotArgs, " ")
	for _, want := range []string{"issue list", "--limit 3", "--state closed", "--repo o/r", "assignees", "updatedAt"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("args %q missing %q", joined, want)
		}
	}
	// default limit and omitted state
	if _, err := Issues(context.Background(), r, "", "", "", 0); err != nil {
		t.Fatal(err)
	}
	joined = strings.Join(gotArgs, " ")
	if !strings.Contains(joined, "--limit 20") || strings.Contains(joined, "--state") || strings.Contains(joined, "--repo") {
		t.Fatalf("default limit/state/repo wrong: %q", joined)
	}
}

func TestIssueViewSurfacesError(t *testing.T) {
	r := func(_ context.Context, _ string, _ string, _ ...string) ([]byte, error) {
		return []byte("gh: Not Found (HTTP 404)"), errors.New("exit status 1")
	}
	_, err := IssueView(context.Background(), r, "", "", 999)
	if err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("err = %v, want gh output included", err)
	}
}

func TestIssuePrompt(t *testing.T) {
	iss := Issue{Number: 12, Title: "Add X", Body: "  do the thing\n", URL: "https://example/12"}
	iss.Labels = append(iss.Labels, IssueLabel{Name: "feature"})
	p := iss.Prompt()
	for _, want := range []string{"#12", "Add X", "Labels: feature", "do the thing", "https://example/12"} {
		if !strings.Contains(p, want) {
			t.Fatalf("prompt %q missing %q", p, want)
		}
	}
	if strings.Contains(p, "  do the thing") {
		t.Fatalf("prompt body should be trimmed: %q", p)
	}
}

func jsonFields(args []string) string {
	for i, a := range args {
		if a == "--json" && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func TestPRListArgsAndParse(t *testing.T) {
	var gotArgs []string
	r := func(_ context.Context, _ string, name string, args ...string) ([]byte, error) {
		if name != "gh" {
			t.Fatalf("expected gh, got %q", name)
		}
		gotArgs = args
		return []byte(`[{"number":5,"title":"Fix","state":"OPEN","url":"https://example/pr/5","headRefName":"feat","baseRefName":"main","isDraft":false,"author":{"login":"dev"}}]`), nil
	}
	prs, err := PRList(context.Background(), r, "dir", "o/r", "open", 2)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(gotArgs, " ")
	for _, want := range []string{"pr list", "--limit 2", "--state open", "--repo o/r"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("args %q missing %q", joined, want)
		}
	}
	for _, field := range []string{"number", "title", "state", "url", "headRefName", "baseRefName", "isDraft", "author"} {
		if !strings.Contains(jsonFields(gotArgs), field) {
			t.Fatalf("--json %q missing field %q", jsonFields(gotArgs), field)
		}
	}
	if len(prs) != 1 || prs[0].Number != 5 || prs[0].HeadRefName != "feat" || prs[0].BaseRefName != "main" || prs[0].Author.Login != "dev" {
		t.Fatalf("prs = %+v", prs)
	}
}

func TestPRViewArgsAndParse(t *testing.T) {
	var gotArgs []string
	r := func(_ context.Context, _ string, _ string, args ...string) ([]byte, error) {
		gotArgs = args
		return []byte(`{"number":9,"title":"T","state":"OPEN","url":"https://example/pr/9","body":"desc","additions":3,"deletions":1,"changedFiles":2,"mergeable":"MERGEABLE","reviewDecision":"APPROVED"}`), nil
	}
	d, err := PRView(context.Background(), r, "", "o/r", 9)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(gotArgs, " ")
	for _, want := range []string{"pr view", " 9", "--repo o/r", "reviewDecision", "mergeable", "changedFiles"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("args %q missing %q", joined, want)
		}
	}
	if d.Number != 9 || d.Body != "desc" || d.Additions != 3 || d.ChangedFiles != 2 || d.Mergeable != "MERGEABLE" || d.ReviewDecision != "APPROVED" {
		t.Fatalf("detail = %+v", d)
	}
}

func TestCreatePRArgsAndURL(t *testing.T) {
	var gotArgs []string
	r := func(_ context.Context, _ string, _ string, args ...string) ([]byte, error) {
		gotArgs = args
		return []byte("Warning: 3 uncommitted changes\nCreating pull request for feat into main in o/r\n\nhttps://github.com/o/r/pull/42\n"), nil
	}
	url, err := CreatePR(context.Background(), r, "dir", CreatePROptions{
		Title: "Add X", Body: "body text", Base: "main", Head: "feat", Repo: "o/r", Draft: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if url != "https://github.com/o/r/pull/42" {
		t.Fatalf("url = %q", url)
	}
	joined := strings.Join(gotArgs, " ")
	for _, want := range []string{"pr create", "--title Add X", "--body body text", "--base main", "--head feat", "--repo o/r", "--draft"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("args %q missing %q", joined, want)
		}
	}
}

func TestCreatePRFillAndTitleRequired(t *testing.T) {
	var gotArgs []string
	r := func(_ context.Context, _ string, _ string, args ...string) ([]byte, error) {
		gotArgs = args
		return []byte("https://github.com/o/r/pull/43"), nil
	}
	if _, err := CreatePR(context.Background(), r, "", CreatePROptions{Fill: true}); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(gotArgs, " ")
	if !strings.Contains(joined, "--fill") || strings.Contains(joined, "--title") {
		t.Fatalf("fill-only args wrong: %v", gotArgs)
	}
	// An explicit title/body must still be passed alongside --fill (gh gives it precedence).
	if _, err := CreatePR(context.Background(), r, "", CreatePROptions{Fill: true, Title: "T", Body: "B"}); err != nil {
		t.Fatal(err)
	}
	joined = strings.Join(gotArgs, " ")
	for _, want := range []string{"--fill", "--title T", "--body B"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("fill+explicit args %q missing %q", joined, want)
		}
	}
	if _, err := CreatePR(context.Background(), r, "", CreatePROptions{Body: "x"}); err == nil {
		t.Fatal("expected an error when title is missing and --fill is not set")
	}
}

func TestCreatePRSurfacesError(t *testing.T) {
	r := func(_ context.Context, _ string, _ string, _ ...string) ([]byte, error) {
		return []byte("pull request create failed: GraphQL: No commits"), errors.New("exit status 1")
	}
	if _, err := CreatePR(context.Background(), r, "", CreatePROptions{Title: "x"}); err == nil || !strings.Contains(err.Error(), "No commits") {
		t.Fatalf("err = %v, want gh output included", err)
	}
}

func TestPRDiffArgsAndPassthrough(t *testing.T) {
	var gotArgs []string
	r := func(_ context.Context, _ string, _ string, args ...string) ([]byte, error) {
		gotArgs = args
		return []byte("diff --git a/x b/x\n+added\n"), nil
	}
	diff, err := PRDiff(context.Background(), r, "dir", "o/r", 11)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(gotArgs, " ")
	for _, want := range []string{"pr diff", " 11", "--repo o/r"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("args %q missing %q", joined, want)
		}
	}
	if !strings.Contains(diff, "+added") {
		t.Fatalf("diff = %q", diff)
	}
	// Empty repo must omit --repo.
	r2 := func(_ context.Context, _ string, _ string, args ...string) ([]byte, error) {
		gotArgs = args
		return []byte(""), nil
	}
	if _, err := PRDiff(context.Background(), r2, "", "", 1); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(gotArgs, " "), "--repo") {
		t.Fatalf("--repo should be omitted when repo empty: %v", gotArgs)
	}
	if _, err := PRDiff(context.Background(), func(_ context.Context, _ string, _ string, _ ...string) ([]byte, error) {
		return []byte("gh: not found"), errors.New("exit status 1")
	}, "", "", 1); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("err = %v, want gh output included", err)
	}
}

func TestReviewPrompt(t *testing.T) {
	d := PRDetail{
		PR: PR{Number: 3, Title: "Fix bug", URL: "https://example/pr/3", HeadRefName: "fix", BaseRefName: "main"},
	}
	d.Additions, d.Deletions, d.ChangedFiles, d.Body = 4, 2, 2, "  details here  "
	p := ReviewPrompt(d, "  diff --git a/x b/x\n+added  ")
	for _, want := range []string{"#3", "Fix bug", "https://example/pr/3", "fix→main", "+4 -2", "details here", "+added", "file:line"} {
		if !strings.Contains(p, want) {
			t.Fatalf("prompt %q missing %q", p, want)
		}
	}
	if strings.Contains(p, "  details here") || strings.Contains(p, "  diff --git") {
		t.Fatalf("prompt should trim body/diff: %q", p)
	}
	// Empty diff must not tell the agent to "review the diff above".
	empty := ReviewPrompt(PRDetail{PR: PR{Number: 1, Title: "t"}}, "   ")
	if strings.Contains(empty, "diff above") || !strings.Contains(empty, "pull request described above") {
		t.Fatalf("empty-diff prompt wording wrong: %q", empty)
	}
}

func TestReviewCommentsArgsAndResolve(t *testing.T) {
	var calls [][]string
	r := func(_ context.Context, _ string, name string, args ...string) ([]byte, error) {
		calls = append(calls, append([]string{name}, args...))
		if name == "gh" && len(args) >= 1 && args[0] == "repo" {
			return []byte(`{"nameWithOwner":"octo/repo"}`), nil
		}
		return []byte(`[[{"id":1,"path":"a.go","line":9,"body":"fix this","html_url":"https://example/c/1","user":{"login":"rev"},"created_at":"2026-10-12T00:00:00Z"}],[{"id":2,"path":"b.go","line":3,"body":"page 2","user":{"login":"rev"}}]]`), nil
	}
	cs, err := ReviewComments(context.Background(), r, "dir", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 {
		t.Fatalf("expected repo view then api, got %v", calls)
	}
	if strings.Join(calls[0], " ") != "gh repo view --json nameWithOwner" {
		t.Fatalf("first call = %v", calls[0])
	}
	if api := strings.Join(calls[1], " "); api != "gh api --paginate --slurp repos/octo/repo/pulls/5/comments" {
		t.Fatalf("api call = %q", api)
	}
	if len(cs) != 2 || cs[0].Path != "a.go" || cs[0].Line != 9 || cs[0].Body != "fix this" || cs[0].User.Login != "rev" || cs[1].Path != "b.go" {
		t.Fatalf("comments = %+v", cs)
	}
}

func TestReviewCommentsExplicitRepoAndErrors(t *testing.T) {
	var gotArgs []string
	r := func(_ context.Context, _ string, _ string, args ...string) ([]byte, error) {
		gotArgs = args
		return []byte("[]"), nil
	}
	if _, err := ReviewComments(context.Background(), r, "", "octo/repo", 7); err != nil {
		t.Fatal(err)
	}
	if strings.Join(gotArgs, " ") != "api --paginate --slurp repos/octo/repo/pulls/7/comments" {
		t.Fatalf("args = %v", gotArgs)
	}
	for _, bad := range []string{"bad repo", "a/b/c", "../user", "/x", "octo/"} {
		if _, err := ReviewComments(context.Background(), r, "", bad, 7); err == nil {
			t.Fatalf("expected an error for malformed repo %q", bad)
		}
	}
	if _, err := ReviewComments(context.Background(), r, "", "octo/repo", 0); err == nil {
		t.Fatal("expected an error for number < 1")
	}
	if _, err := ReviewComments(context.Background(), func(_ context.Context, _ string, _ string, _ ...string) ([]byte, error) {
		return []byte("gh: HTTP 404"), errors.New("exit status 1")
	}, "", "octo/repo", 7); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("err = %v, want gh output included", err)
	}
	// repo resolution failure and empty nameWithOwner both error.
	if _, err := ReviewComments(context.Background(), func(_ context.Context, _ string, _ string, _ ...string) ([]byte, error) {
		return []byte("gh: not logged in"), errors.New("exit status 1")
	}, "", "", 7); err == nil || !strings.Contains(err.Error(), "not logged in") {
		t.Fatalf("err = %v, want gh repo view output included", err)
	}
	if _, err := ReviewComments(context.Background(), func(_ context.Context, _ string, _ string, _ ...string) ([]byte, error) {
		return []byte(`{"nameWithOwner":""}`), nil
	}, "", "", 7); err == nil {
		t.Fatal("expected an error for an empty resolved repo")
	}
}

func TestFixPrompt(t *testing.T) {
	d := PRDetail{PR: PR{Number: 4, Title: "Fix", URL: "https://example/pr/4"}}
	cs := []ReviewComment{
		{Path: "a.go", Line: 9, Body: "  rename this  ", User: IssueAuthor{Login: "rev"}},
		{Path: "b.go", Body: "add a test"},
	}
	p := FixPrompt(d, cs)
	for _, want := range []string{"#4", "Fix", "https://example/pr/4", "2 review comment(s)", "a.go:9", "(by rev)", "rename this", "b.go", "add a test", "Apply fixes"} {
		if !strings.Contains(p, want) {
			t.Fatalf("prompt %q missing %q", p, want)
		}
	}
	if strings.Contains(p, "  rename this") {
		t.Fatalf("comment body should be trimmed: %q", p)
	}
	if empty := FixPrompt(d, nil); !strings.Contains(empty, "No review comments") {
		t.Fatalf("empty fix prompt wrong: %q", empty)
	}
}
