package githubflow

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseMention(t *testing.T) {
	cases := []struct {
		name    string
		comment string
		trigger string
		want    string
		ok      bool
	}{
		{
			name:    "following lines",
			comment: "Please have a look\n@cc fix the failing tests\nand open a PR",
			want:    "fix the failing tests\nand open a PR",
			ok:      true,
		},
		{
			name:    "same line and following lines",
			comment: "@createcode: add a test\nthen run go vet",
			want:    "add a test\nthen run go vet",
			ok:      true,
		},
		{
			name:    "crlf",
			comment: "@cc do it\r\nsecond",
			want:    "do it\nsecond",
			ok:      true,
		},
		{
			name:    "multiple mentions merge",
			comment: "@createcode first\nkeep this\n@cc second",
			want:    "first\nkeep this\nsecond",
			ok:      true,
		},
		{
			name:    "fenced mention ignored",
			comment: "```\n@cc do it\n```",
			ok:      false,
		},
		{
			name:    "code block content ignored",
			comment: "@cc fix this:\n```go\nfunc main() {}\n```\nafter",
			want:    "fix this:\nafter",
			ok:      true,
		},
		{
			name:    "quoted mention ignored",
			comment: "> @cc do it",
			ok:      false,
		},
		{
			name:    "quoted line inside prompt ignored",
			comment: "@cc fix it\n> old text\nnow",
			want:    "fix it\nnow",
			ok:      true,
		},
		{
			name:    "mid line mention ignored",
			comment: "please ask @cc to do it",
			ok:      false,
		},
		{
			name:    "bare mention",
			comment: "@cc",
			ok:      false,
		},
		{
			name:    "custom trigger",
			comment: "@bot run the tests",
			trigger: "@bot",
			want:    "run the tests",
			ok:      true,
		},
		{
			name:    "custom trigger without at",
			comment: "@helper: check",
			trigger: "helper",
			want:    "check",
			ok:      true,
		},
		{
			name:    "empty comment",
			comment: "",
			ok:      false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseMention(tc.comment, tc.trigger)
			if ok != tc.ok || got != tc.want {
				t.Fatalf("ParseMention(%q, %q) = (%q, %v), want (%q, %v)", tc.comment, tc.trigger, got, ok, tc.want, tc.ok)
			}
		})
	}
}

const issueCommentJSON = `{
  "action": "created",
  "issue": {
    "number": 7,
    "html_url": "https://github.com/o/r/pull/7",
    "pull_request": {"url": "https://api.github.com/repos/o/r/pulls/7"}
  },
  "comment": {
    "id": 99,
    "body": "@cc fix the tests",
    "html_url": "https://github.com/o/r/pull/7#issuecomment-99",
    "author_association": "MEMBER",
    "user": {"login": "alice"}
  },
  "repository": {"full_name": "o/r"}
}`

const reviewCommentJSON = `{
  "action": "created",
  "pull_request": {
    "number": 8,
    "html_url": "https://github.com/o/r/pull/8",
    "head": {"ref": "feature/x"},
    "base": {"ref": "main"}
  },
  "comment": {
    "id": 100,
    "body": "@createcode address this thread",
    "html_url": "https://github.com/o/r/pull/8#discussion_r100",
    "author_association": "OWNER",
    "user": {"login": "bob"}
  },
  "repository": {"full_name": "o/r"}
}`

func TestParseEventIssueComment(t *testing.T) {
	ev, err := ParseEvent([]byte(issueCommentJSON))
	if err != nil {
		t.Fatal(err)
	}
	if ev.Kind != KindIssueComment || ev.Action != "created" || ev.Repo != "o/r" || ev.Number != 7 {
		t.Fatalf("event = %+v", ev)
	}
	if ev.CommentID != 99 || ev.Author != "alice" || ev.AuthorAssociation != "MEMBER" {
		t.Fatalf("comment fields = %+v", ev)
	}
	if ev.Branch != "" {
		t.Fatalf("issue_comment branch = %q, want empty (resolved later)", ev.Branch)
	}
	if !strings.Contains(ev.Body, "@cc") || ev.CommentURL == "" || ev.PRURL == "" {
		t.Fatalf("missing body/url: %+v", ev)
	}
}

func TestParseEventReviewComment(t *testing.T) {
	ev, err := ParseEvent([]byte(reviewCommentJSON))
	if err != nil {
		t.Fatal(err)
	}
	if ev.Kind != KindPRReviewComment || ev.Number != 8 {
		t.Fatalf("event = %+v", ev)
	}
	if ev.Branch != "feature/x" || ev.BaseBranch != "main" {
		t.Fatalf("branches = %q -> %q", ev.Branch, ev.BaseBranch)
	}
	if ev.CommentID != 100 || ev.Author != "bob" {
		t.Fatalf("comment fields = %+v", ev)
	}
}

func TestParseEventExplicitKind(t *testing.T) {
	ev, err := ParseEvent([]byte(strings.Replace(issueCommentJSON, `"action": "created",`, `"action": "created", "kind": "issue_comment",`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	if ev.Kind != KindIssueComment {
		t.Fatalf("kind = %q", ev.Kind)
	}
}

func TestParseEventInvalid(t *testing.T) {
	cases := []struct {
		name string
		json string
		want string
	}{
		{name: "not json", json: `{`, want: "parse event JSON"},
		{name: "no action", json: `{"repository":{"full_name":"o/r"},"comment":{"id":1,"body":"x","author_association":"MEMBER","user":{"login":"a"}},"issue":{"number":1,"pull_request":{}}}`, want: "missing field action"},
		{name: "no repository", json: `{"action":"created","comment":{"id":1,"body":"x","author_association":"MEMBER","user":{"login":"a"}},"issue":{"number":1,"pull_request":{}}}`, want: "repository.full_name"},
		{name: "bad repository", json: `{"action":"created","repository":{"full_name":"o"},"comment":{"id":1,"body":"x","author_association":"MEMBER","user":{"login":"a"}},"issue":{"number":1,"pull_request":{}}}`, want: "invalid repository"},
		{name: "no comment", json: `{"action":"created","repository":{"full_name":"o/r"},"issue":{"number":1,"pull_request":{}}}`, want: "missing field comment"},
		{name: "no comment id", json: `{"action":"created","repository":{"full_name":"o/r"},"comment":{"body":"x","author_association":"MEMBER","user":{"login":"a"}},"issue":{"number":1,"pull_request":{}}}`, want: "comment.id"},
		{name: "no comment body", json: `{"action":"created","repository":{"full_name":"o/r"},"comment":{"id":1,"author_association":"MEMBER","user":{"login":"a"}},"issue":{"number":1,"pull_request":{}}}`, want: "comment.body"},
		{name: "no login", json: `{"action":"created","repository":{"full_name":"o/r"},"comment":{"id":1,"body":"x","author_association":"MEMBER"},"issue":{"number":1,"pull_request":{}}}`, want: "comment.user.login"},
		{name: "no association", json: `{"action":"created","repository":{"full_name":"o/r"},"comment":{"id":1,"body":"x","user":{"login":"a"}},"issue":{"number":1,"pull_request":{}}}`, want: "comment.author_association"},
		{name: "issue not a pr", json: `{"action":"created","repository":{"full_name":"o/r"},"comment":{"id":1,"body":"x","author_association":"MEMBER","user":{"login":"a"}},"issue":{"number":1}}`, want: "issue.pull_request"},
		{name: "no issue number", json: `{"action":"created","repository":{"full_name":"o/r"},"comment":{"id":1,"body":"x","author_association":"MEMBER","user":{"login":"a"}},"issue":{"pull_request":{}}}`, want: "issue.number"},
		{name: "review without head", json: `{"action":"created","repository":{"full_name":"o/r"},"comment":{"id":1,"body":"x","author_association":"MEMBER","user":{"login":"a"}},"pull_request":{"number":2,"head":{}}}`, want: "pull_request.head.ref"},
		{name: "no shape", json: `{"action":"created","repository":{"full_name":"o/r"},"comment":{"id":1,"body":"x","author_association":"MEMBER","user":{"login":"a"}}}`, want: "cannot determine event kind"},
		{name: "unknown kind", json: `{"action":"created","kind":"push","repository":{"full_name":"o/r"},"comment":{"id":1,"body":"x","author_association":"MEMBER","user":{"login":"a"}},"issue":{"number":1,"pull_request":{}}}`, want: "unsupported event kind"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseEvent([]byte(tc.json))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want substring %q", err, tc.want)
			}
		})
	}
}

type memStore struct {
	ids map[int64]bool
}

func newMemStore() *memStore { return &memStore{ids: map[int64]bool{}} }

func (m *memStore) Claim(id int64) (bool, error) {
	if m.ids[id] {
		return false, nil
	}
	m.ids[id] = true
	return true, nil
}

type harness struct {
	calls       []string
	commentBody string
	wtName      string
	wtNumber    int
	agentDir    string
	agentPrompt string
	agentCalls  int
	logs        []string
	store       *memStore
	agentErr    error
	worktreeErr error
}

func (h *harness) deps() Deps {
	return Deps{
		Runner: func(_ context.Context, dir, name string, args ...string) ([]byte, error) {
			h.calls = append(h.calls, name+" "+strings.Join(args, " "))
			switch {
			case name == "gh" && len(args) >= 2 && args[0] == "pr" && args[1] == "view":
				return []byte(`{"number":7,"headRefName":"feature/x","baseRefName":"main"}`), nil
			case name == "gh" && len(args) >= 2 && args[0] == "pr" && args[1] == "comment":
				for i, a := range args {
					if a == "--body-file" && i+1 < len(args) {
						data, err := os.ReadFile(args[i+1])
						if err != nil {
							return nil, err
						}
						h.commentBody = string(data)
					}
				}
				return []byte("https://github.com/o/r/pull/7#issuecomment-1\n"), nil
			default:
				return nil, errors.New("unexpected command: " + name + " " + strings.Join(args, " "))
			}
		},
		Dir:      "repo",
		RepoRoot: "repo",
		Worktree: func(_ context.Context, _ string, name string, ev Event) (string, error) {
			h.wtName, h.wtNumber = name, ev.Number
			if h.worktreeErr != nil {
				return "", h.worktreeErr
			}
			return filepath.Join("repo", ".createcode", "worktrees", name), nil
		},
		Agent: func(_ context.Context, dir, prompt string) (string, error) {
			h.agentCalls++
			h.agentDir, h.agentPrompt = dir, prompt
			return "All tests pass.", h.agentErr
		},
		Store: h.store,
		Log: func(format string, args ...any) {
			h.logs = append(h.logs, fmt.Sprintf(format, args...))
		},
	}
}

func (h *harness) commentCalls() int {
	n := 0
	for _, c := range h.calls {
		if strings.HasPrefix(c, "gh pr comment") {
			n++
		}
	}
	return n
}

func issueEvent() Event {
	return Event{
		Kind:              KindIssueComment,
		Action:            "created",
		Repo:              "o/r",
		Number:            7,
		CommentID:         99,
		Body:              "@cc fix the tests\nand run go vet",
		Author:            "alice",
		AuthorAssociation: "MEMBER",
		CommentURL:        "https://github.com/o/r/pull/7#issuecomment-99",
	}
}

func TestHandleIssueComment(t *testing.T) {
	h := &harness{store: newMemStore()}
	res, err := Handle(context.Background(), issueEvent(), h.deps())
	if err != nil {
		t.Fatal(err)
	}
	if !res.Handled || res.Branch != "feature/x" || res.Reply != "All tests pass." {
		t.Fatalf("result = %+v", res)
	}
	if h.wtName != "gh-7-99" || h.wtNumber != 7 {
		t.Fatalf("worktree name/number = %q/%d", h.wtName, h.wtNumber)
	}
	if h.agentPrompt != "fix the tests\nand run go vet" {
		t.Fatalf("agent prompt = %q", h.agentPrompt)
	}
	if h.agentCalls != 1 || h.commentCalls() != 1 {
		t.Fatalf("agent calls = %d, comment calls = %d", h.agentCalls, h.commentCalls())
	}
	if !strings.Contains(h.commentBody, "All tests pass.") || !strings.Contains(h.commentBody, "@alice") {
		t.Fatalf("comment body = %q", h.commentBody)
	}
	if !h.store.ids[99] {
		t.Fatal("comment id was not recorded")
	}
}

func TestHandleReviewCommentUsesPayloadBranch(t *testing.T) {
	h := &harness{store: newMemStore()}
	ev := Event{
		Kind:              KindPRReviewComment,
		Action:            "created",
		Repo:              "o/r",
		Number:            8,
		Branch:            "feature/x",
		BaseBranch:        "main",
		CommentID:         100,
		Body:              "@createcode address this thread",
		Author:            "bob",
		AuthorAssociation: "OWNER",
	}
	res, err := Handle(context.Background(), ev, h.deps())
	if err != nil {
		t.Fatal(err)
	}
	if !res.Handled || res.Branch != "feature/x" {
		t.Fatalf("result = %+v", res)
	}
	for _, c := range h.calls {
		if strings.HasPrefix(c, "gh pr view") {
			t.Fatalf("branch was in the payload but PRView was still called: %v", h.calls)
		}
	}
}

func TestHandleDuplicateSkipsSecondRun(t *testing.T) {
	h := &harness{store: newMemStore()}
	ev := issueEvent()
	if _, err := Handle(context.Background(), ev, h.deps()); err != nil {
		t.Fatal(err)
	}
	res, err := Handle(context.Background(), ev, h.deps())
	if err != nil {
		t.Fatal(err)
	}
	if res.Handled || res.Reason != "duplicate" {
		t.Fatalf("second result = %+v", res)
	}
	if h.agentCalls != 1 || h.commentCalls() != 1 {
		t.Fatalf("agent calls = %d, comment calls = %d", h.agentCalls, h.commentCalls())
	}
}

func TestHandleRejectsUnauthorizedAuthor(t *testing.T) {
	h := &harness{store: newMemStore()}
	ev := issueEvent()
	ev.AuthorAssociation = "CONTRIBUTOR"
	res, err := Handle(context.Background(), ev, h.deps())
	if err != nil {
		t.Fatal(err)
	}
	if res.Handled || res.Reason != "unauthorized" {
		t.Fatalf("result = %+v", res)
	}
	if len(h.calls) != 0 || h.agentCalls != 0 {
		t.Fatalf("unauthorized event caused work: %v agent=%d", h.calls, h.agentCalls)
	}
	if len(h.logs) != 1 || !strings.Contains(h.logs[0], "CONTRIBUTOR") {
		t.Fatalf("logs = %v", h.logs)
	}
	if len(h.store.ids) != 0 {
		t.Fatal("unauthorized comment must not be recorded")
	}
}

func TestHandleSkipsNonCreatedAndNoMention(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*Event)
		reason string
	}{
		{name: "action", mutate: func(e *Event) { e.Action = "edited" }, reason: "action"},
		{name: "no mention", mutate: func(e *Event) { e.Body = "just a normal comment" }, reason: "no-mention"},
		{name: "bare mention", mutate: func(e *Event) { e.Body = "@cc" }, reason: "no-mention"},
		{name: "quoted mention", mutate: func(e *Event) { e.Body = "> @cc do it" }, reason: "no-mention"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := &harness{store: newMemStore()}
			ev := issueEvent()
			tc.mutate(&ev)
			res, err := Handle(context.Background(), ev, h.deps())
			if err != nil {
				t.Fatal(err)
			}
			if res.Handled || res.Reason != tc.reason {
				t.Fatalf("result = %+v", res)
			}
			if len(h.calls) != 0 || h.agentCalls != 0 {
				t.Fatalf("skipped event caused work: %v agent=%d", h.calls, h.agentCalls)
			}
		})
	}
}

func TestHandleAgentFailureKeepsCommentClaimed(t *testing.T) {
	h := &harness{store: newMemStore(), agentErr: errors.New("model unavailable")}
	ev := issueEvent()
	if _, err := Handle(context.Background(), ev, h.deps()); err == nil || !strings.Contains(err.Error(), "model unavailable") {
		t.Fatalf("err = %v", err)
	}
	if !h.store.ids[99] {
		t.Fatal("comment must stay claimed after a failed run")
	}
	res, err := Handle(context.Background(), ev, h.deps())
	if err != nil {
		t.Fatal(err)
	}
	if res.Reason != "duplicate" || h.agentCalls != 1 {
		t.Fatalf("result = %+v agent calls = %d", res, h.agentCalls)
	}
}

func TestHandlePRViewFailureDoesNotClaim(t *testing.T) {
	h := &harness{store: newMemStore()}
	deps := h.deps()
	deps.Runner = func(context.Context, string, string, ...string) ([]byte, error) {
		return []byte("gh: not found"), errors.New("exit 1")
	}
	_, err := Handle(context.Background(), issueEvent(), deps)
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("err = %v", err)
	}
	if len(h.store.ids) != 0 {
		t.Fatal("comment must not be claimed before the branch is known")
	}
}

func TestHandleCommentPostFailure(t *testing.T) {
	h := &harness{store: newMemStore()}
	deps := h.deps()
	inner := deps.Runner
	deps.Runner = func(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
		if name == "gh" && len(args) >= 2 && args[0] == "pr" && args[1] == "comment" {
			return []byte("gh: forbidden"), errors.New("exit 1")
		}
		return inner(ctx, dir, name, args...)
	}
	_, err := Handle(context.Background(), issueEvent(), deps)
	if err == nil || !strings.Contains(err.Error(), "forbidden") {
		t.Fatalf("err = %v", err)
	}
}

func TestHandleValidatesDeps(t *testing.T) {
	base := (&harness{store: newMemStore()}).deps()
	cases := map[string]func(*Deps){
		"Runner":   func(d *Deps) { d.Runner = nil },
		"Dir":      func(d *Deps) { d.Dir = "" },
		"RepoRoot": func(d *Deps) { d.RepoRoot = "" },
		"Worktree": func(d *Deps) { d.Worktree = nil },
		"Agent":    func(d *Deps) { d.Agent = nil },
		"Store":    func(d *Deps) { d.Store = nil },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			d := base
			mutate(&d)
			if _, err := Handle(context.Background(), issueEvent(), d); err == nil || !strings.Contains(err.Error(), name) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestHandleUnknownKind(t *testing.T) {
	h := &harness{store: newMemStore()}
	ev := issueEvent()
	ev.Kind = "push"
	if _, err := Handle(context.Background(), ev, h.deps()); err == nil || !strings.Contains(err.Error(), "unsupported event kind") {
		t.Fatalf("err = %v", err)
	}
}

func TestFileStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "processed.json")
	s := NewFileStore(path)
	claimed, err := s.Claim(42)
	if err != nil || !claimed {
		t.Fatalf("first claim: claimed=%v err=%v", claimed, err)
	}
	if claimed, err := s.Claim(42); err != nil || claimed {
		t.Fatalf("second claim: claimed=%v err=%v", claimed, err)
	}
	if claimed, err := s.Claim(7); err != nil || !claimed {
		t.Fatalf("claim 7: claimed=%v err=%v", claimed, err)
	}
	reopened := NewFileStore(path)
	for _, id := range []int64{7, 42} {
		if claimed, err := reopened.Claim(id); err != nil || claimed {
			t.Fatalf("id %d: claimed=%v err=%v", id, claimed, err)
		}
	}
	if claimed, err := reopened.Claim(99); err != nil || !claimed {
		t.Fatalf("unknown id: claimed=%v err=%v", claimed, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "\r") {
		t.Fatalf("ledger contains CR: %q", data)
	}
	if _, err := os.Stat(path + ".lock"); !os.IsNotExist(err) {
		t.Fatalf("lock file was not released: %v", err)
	}
}

func TestFileStoreClaimIsExclusiveAcrossInstances(t *testing.T) {
	path := filepath.Join(t.TempDir(), "processed.json")
	const workers = 8
	results := make(chan bool, workers)
	for i := 0; i < workers; i++ {
		go func() {
			claimed, err := NewFileStore(path).Claim(555)
			if err != nil {
				t.Errorf("claim: %v", err)
				results <- false
				return
			}
			results <- claimed
		}()
	}
	wins := 0
	for i := 0; i < workers; i++ {
		if <-results {
			wins++
		}
	}
	if wins != 1 {
		t.Fatalf("claimed by %d workers, want exactly 1", wins)
	}
}

func TestFileStoreCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "processed.json")
	if err := os.WriteFile(path, []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := NewFileStore(path)
	if _, err := s.Claim(1); err == nil {
		t.Fatal("expected a parse error on claim")
	}
}

func TestParseMentionFences(t *testing.T) {
	cases := []struct {
		name    string
		comment string
		want    string
		ok      bool
	}{
		{
			name:    "longer fence stays closed by same length",
			comment: "````markdown\n```\n@cc do it\n```\n````",
			ok:      false,
		},
		{
			name:    "longer fence opened then real prompt",
			comment: "````markdown\n```\nignored\n```\n````\n@cc do it",
			want:    "do it",
			ok:      true,
		},
		{
			name:    "mixed markers do not close",
			comment: "```\n~~~\n@cc do it\n~~~\n```\n@cc real",
			want:    "real",
			ok:      true,
		},
		{
			name:    "tilde fence",
			comment: "~~~\n@cc ignored\n~~~\n@cc run",
			want:    "run",
			ok:      true,
		},
		{
			name:    "two backticks are not a fence",
			comment: "``\n@cc run\n``",
			want:    "run\n``",
			ok:      true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseMention(tc.comment, "")
			if ok != tc.ok || got != tc.want {
				t.Fatalf("ParseMention(%q) = (%q, %v), want (%q, %v)", tc.comment, got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestParseMentionInvalidTriggerKeepsBuiltin(t *testing.T) {
	got, ok := ParseMention("@cc do it", "@")
	if !ok || got != "do it" {
		t.Fatalf("got (%q, %v)", got, ok)
	}
}

func TestParseEventRejectsNullPullRequest(t *testing.T) {
	body := strings.Replace(issueCommentJSON, `"pull_request": {"url": "https://api.github.com/repos/o/r/pulls/7"}`, `"pull_request": null`, 1)
	if _, err := ParseEvent([]byte(body)); err == nil || !strings.Contains(err.Error(), "issue.pull_request") {
		t.Fatalf("err = %v", err)
	}
}

func TestParseEventRejectsUnsafeRepo(t *testing.T) {
	for _, repo := range []string{"../..", "o/r x", "-o/r", "o/r/../x"} {
		body := strings.Replace(issueCommentJSON, `"full_name": "o/r"`, `"full_name": "`+repo+`"`, 1)
		if _, err := ParseEvent([]byte(body)); err == nil || !strings.Contains(err.Error(), "invalid repository") {
			t.Fatalf("repo %q: err = %v", repo, err)
		}
	}
}

func TestHandleInvalidEvent(t *testing.T) {
	h := &harness{store: newMemStore()}
	cases := []struct {
		name   string
		mutate func(*Event)
		want   string
	}{
		{name: "number", mutate: func(e *Event) { e.Number = 0 }, want: "pull request number"},
		{name: "comment id", mutate: func(e *Event) { e.CommentID = 0 }, want: "comment.id"},
		{name: "repo traversal", mutate: func(e *Event) { e.Repo = "../.." }, want: "invalid repository"},
		{name: "author", mutate: func(e *Event) { e.Author = " " }, want: "comment.user.login"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev := issueEvent()
			tc.mutate(&ev)
			if _, err := Handle(context.Background(), ev, h.deps()); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want substring %q", err, tc.want)
			}
		})
	}
	if len(h.calls) != 0 || h.agentCalls != 0 {
		t.Fatalf("invalid event caused work: %v agent=%d", h.calls, h.agentCalls)
	}
}

func TestHandleWorktreeFailureKeepsCommentClaimed(t *testing.T) {
	h := &harness{store: newMemStore(), worktreeErr: errors.New("branch missing")}
	ev := issueEvent()
	if _, err := Handle(context.Background(), ev, h.deps()); err == nil || !strings.Contains(err.Error(), "branch missing") {
		t.Fatalf("err = %v", err)
	}
	if !h.store.ids[99] {
		t.Fatal("comment must stay claimed after a worktree failure")
	}
	res, err := Handle(context.Background(), ev, h.deps())
	if err != nil {
		t.Fatal(err)
	}
	if res.Reason != "duplicate" {
		t.Fatalf("result = %+v", res)
	}
}

func TestHandleUsesBodyFile(t *testing.T) {
	h := &harness{store: newMemStore()}
	if _, err := Handle(context.Background(), issueEvent(), h.deps()); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(h.calls, "\n")
	if !strings.Contains(joined, "--body-file") || strings.Contains(joined, "--body ") {
		t.Fatalf("comment must be posted with --body-file: %v", h.calls)
	}
	if h.commentBody == "" {
		t.Fatal("body file was empty")
	}
}

func TestCommentBodyTruncates(t *testing.T) {
	body := commentBody(issueEvent(), strings.Repeat("a", 100000))
	if got := len([]rune(body)); got > commentBodyLimit {
		t.Fatalf("body length = %d, want <= %d", got, commentBodyLimit)
	}
	if !strings.Contains(body, "(truncated)") {
		t.Fatal("truncated body lacks a marker")
	}
}
