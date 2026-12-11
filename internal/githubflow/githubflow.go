// Package githubflow turns GitHub mention comments into agent runs and posts
// the summary back to the pull request.
package githubflow

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nemuio-o/createcode/internal/github"
)

const (
	KindIssueComment         = "issue_comment"
	KindPRReviewComment      = "pull_request_review_comment"
	commentBodyLimit         = 60000
	maxProcessedIDs          = 10000
	processedFilePermissions = 0o644
)

var builtinMention = regexp.MustCompile(`(?i)^\s*@(?:createcode|cc)(?:[ \t:,\-]+(.*))?$`)

// Event is the subset of a GitHub webhook payload this package acts on.
type Event struct {
	Kind              string
	Action            string
	Repo              string
	Number            int
	Branch            string
	BaseBranch        string
	CommentID         int64
	Body              string
	Author            string
	AuthorAssociation string
	CommentURL        string
	PRURL             string
}

// ParseEvent decodes an issue_comment or pull_request_review_comment payload.
// The kind is taken from an explicit "kind" field or inferred from the shape.
// Every field the flow needs is required, so a partial payload fails loudly
// instead of producing a half-initialized event.
func ParseEvent(data []byte) (Event, error) {
	var p struct {
		Kind        string `json:"kind"`
		Action      string `json:"action"`
		Issue       *issue `json:"issue"`
		PullRequest *pr    `json:"pull_request"`
		Comment     *struct {
			ID                *int64  `json:"id"`
			Body              *string `json:"body"`
			HTMLURL           string  `json:"html_url"`
			AuthorAssociation string  `json:"author_association"`
			User              *struct {
				Login string `json:"login"`
			} `json:"user"`
		} `json:"comment"`
		Repository *struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return Event{}, fmt.Errorf("parse event JSON: %w", err)
	}
	if strings.TrimSpace(p.Action) == "" {
		return Event{}, fmt.Errorf("missing field action")
	}
	if p.Repository == nil || strings.TrimSpace(p.Repository.FullName) == "" {
		return Event{}, fmt.Errorf("missing field repository.full_name")
	}
	repo := strings.TrimSpace(p.Repository.FullName)
	if err := validRepo(repo); err != nil {
		return Event{}, err
	}
	if p.Comment == nil {
		return Event{}, fmt.Errorf("missing field comment")
	}
	if p.Comment.ID == nil || *p.Comment.ID < 1 {
		return Event{}, fmt.Errorf("missing field comment.id")
	}
	if p.Comment.Body == nil {
		return Event{}, fmt.Errorf("missing field comment.body")
	}
	if p.Comment.User == nil || strings.TrimSpace(p.Comment.User.Login) == "" {
		return Event{}, fmt.Errorf("missing field comment.user.login")
	}
	if strings.TrimSpace(p.Comment.AuthorAssociation) == "" {
		return Event{}, fmt.Errorf("missing field comment.author_association")
	}

	kind := strings.TrimSpace(p.Kind)
	if kind == "" {
		switch {
		case p.Issue != nil:
			kind = KindIssueComment
		case p.PullRequest != nil:
			kind = KindPRReviewComment
		default:
			return Event{}, fmt.Errorf("cannot determine event kind: neither issue nor pull_request is present")
		}
	}

	ev := Event{
		Kind:              kind,
		Action:            strings.TrimSpace(p.Action),
		Repo:              repo,
		CommentID:         *p.Comment.ID,
		Body:              *p.Comment.Body,
		CommentURL:        p.Comment.HTMLURL,
		Author:            p.Comment.User.Login,
		AuthorAssociation: p.Comment.AuthorAssociation,
	}
	switch kind {
	case KindIssueComment:
		if p.Issue == nil {
			return Event{}, fmt.Errorf("missing field issue for %s", kind)
		}
		if p.Issue.Number < 1 {
			return Event{}, fmt.Errorf("missing field issue.number")
		}
		if len(p.Issue.PullRequest) == 0 || string(p.Issue.PullRequest) == "null" {
			return Event{}, fmt.Errorf("issue_comment is not on a pull request: missing field issue.pull_request")
		}
		ev.Number = p.Issue.Number
		ev.PRURL = p.Issue.HTMLURL
	case KindPRReviewComment:
		if p.PullRequest == nil {
			return Event{}, fmt.Errorf("missing field pull_request for %s", kind)
		}
		if p.PullRequest.Number < 1 {
			return Event{}, fmt.Errorf("missing field pull_request.number")
		}
		if strings.TrimSpace(p.PullRequest.Head.Ref) == "" {
			return Event{}, fmt.Errorf("missing field pull_request.head.ref")
		}
		ev.Number = p.PullRequest.Number
		ev.Branch = p.PullRequest.Head.Ref
		ev.BaseBranch = p.PullRequest.Base.Ref
		ev.PRURL = p.PullRequest.HTMLURL
	default:
		return Event{}, fmt.Errorf("unsupported event kind %q", kind)
	}
	if err := ev.validate(); err != nil {
		return Event{}, err
	}
	return ev, nil
}

// validate checks the fields Handle relies on. It is shared by ParseEvent and
// direct callers so neither can reach gh with a partial event.
func (e Event) validate() error {
	if e.Kind != KindIssueComment && e.Kind != KindPRReviewComment {
		return fmt.Errorf("unsupported event kind %q", e.Kind)
	}
	if strings.TrimSpace(e.Action) == "" {
		return fmt.Errorf("missing field action")
	}
	if strings.TrimSpace(e.Repo) == "" {
		return fmt.Errorf("missing field repository.full_name")
	}
	if err := validRepo(e.Repo); err != nil {
		return err
	}
	if e.Number < 1 {
		return fmt.Errorf("missing pull request number")
	}
	if e.CommentID < 1 {
		return fmt.Errorf("missing field comment.id")
	}
	if strings.TrimSpace(e.Author) == "" {
		return fmt.Errorf("missing field comment.user.login")
	}
	if strings.TrimSpace(e.AuthorAssociation) == "" {
		return fmt.Errorf("missing field comment.author_association")
	}
	if e.Kind == KindPRReviewComment && strings.TrimSpace(e.Branch) == "" {
		return fmt.Errorf("missing field pull_request.head.ref")
	}
	return nil
}

type issue struct {
	Number      int             `json:"number"`
	HTMLURL     string          `json:"html_url"`
	PullRequest json.RawMessage `json:"pull_request"`
}

type pr struct {
	Number  int    `json:"number"`
	HTMLURL string `json:"html_url"`
	Head    struct {
		Ref string `json:"ref"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
}

var repoPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

func validRepo(repo string) error {
	repo = strings.TrimSpace(repo)
	parts := strings.Split(repo, "/")
	bad := len(parts) != 2 || !repoPattern.MatchString(repo)
	if !bad {
		for _, p := range parts {
			if p == "." || p == ".." || strings.HasPrefix(p, "-") {
				bad = true
			}
		}
	}
	if bad {
		return fmt.Errorf("invalid repository %q (expected owner/name)", repo)
	}
	return nil
}

// ParseMention extracts the task text from a comment that mentions @createcode
// or @cc at the start of a line. Text after the mention and the following lines
// form the prompt; fenced code blocks and quoted (> ) lines are ignored.
// Multiple mentions contribute to the same prompt. trigger is an optional
// additional keyword (with or without a leading @) accepted as a mention.
// It returns ok=false when no mention produced any prompt text.
func ParseMention(comment, trigger string) (string, bool) {
	extra, _ := extraMention(trigger)
	var out []string
	var fenceChar byte
	fenceLen := 0
	found := false
	for _, raw := range strings.Split(strings.ReplaceAll(comment, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		ch, n, isFence := fenceMarker(line)
		if fenceLen > 0 {
			if isFence && ch == fenceChar && n >= fenceLen {
				fenceLen = 0
			}
			continue
		}
		if isFence {
			fenceChar, fenceLen = ch, n
			continue
		}
		if strings.HasPrefix(line, ">") {
			continue
		}
		if rest, ok := mentionText(raw, extra); ok {
			found = true
			if rest != "" {
				out = append(out, rest)
			}
			continue
		}
		if found {
			out = append(out, strings.TrimRight(raw, " \t"))
		}
	}
	prompt := strings.TrimSpace(strings.Join(out, "\n"))
	if !found || prompt == "" {
		return "", false
	}
	return prompt, true
}

func fenceMarker(line string) (byte, int, bool) {
	if len(line) < 3 || (line[0] != '`' && line[0] != '~') {
		return 0, 0, false
	}
	ch := line[0]
	n := 0
	for n < len(line) && line[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	return ch, n, true
}

func extraMention(trigger string) (*regexp.Regexp, error) {
	trigger = strings.TrimSpace(trigger)
	if trigger == "" {
		return nil, nil
	}
	trigger = strings.TrimSpace(strings.TrimPrefix(trigger, "@"))
	if trigger == "" {
		return nil, fmt.Errorf("empty trigger")
	}
	return regexp.Compile(`(?i)^\s*@` + regexp.QuoteMeta(trigger) + `(?:[ \t:,\-]+(.*))?$`)
}

func mentionText(line string, extra *regexp.Regexp) (string, bool) {
	if m := builtinMention.FindStringSubmatch(line); m != nil {
		return strings.TrimSpace(m[1]), true
	}
	if extra != nil {
		if m := extra.FindStringSubmatch(line); m != nil {
			return strings.TrimSpace(m[1]), true
		}
	}
	return "", false
}

// WorktreeFunc prepares an isolated tree for the run and returns its path.
type WorktreeFunc func(ctx context.Context, repoRoot, name string, ev Event) (string, error)

// AgentFunc runs the agent in dir and returns its summary.
type AgentFunc func(ctx context.Context, dir, prompt string) (string, error)

// Store claims comment IDs so a redelivered event runs once. Claim must be
// atomic across processes: it reports whether this caller won the claim.
type Store interface {
	Claim(commentID int64) (bool, error)
}

// Deps are the seams Handle needs. Runner and Dir drive gh; RepoRoot holds the
// managed worktrees and the processed-ID ledger.
type Deps struct {
	Runner   github.Runner
	Dir      string
	RepoRoot string
	Worktree WorktreeFunc
	Agent    AgentFunc
	Store    Store
	Log      func(format string, args ...any)
	Trigger  string
}

// Result reports what Handle did.
type Result struct {
	Handled  bool   `json:"handled"`
	Reason   string `json:"reason,omitempty"`
	Branch   string `json:"branch,omitempty"`
	Worktree string `json:"worktree,omitempty"`
	Reply    string `json:"reply,omitempty"`
}

// Handle executes one mention event: permission check, mention extraction,
// idempotency, worktree setup, agent run, and PR comment. Unauthorized authors,
// non-created actions, comments without a mention, and already-processed
// comments are skipped with a logged reason and no error.
func Handle(ctx context.Context, ev Event, deps Deps) (Result, error) {
	if err := deps.validate(); err != nil {
		return Result{}, err
	}
	ev.Kind = strings.TrimSpace(ev.Kind)
	ev.Action = strings.TrimSpace(ev.Action)
	ev.Repo = strings.TrimSpace(ev.Repo)
	ev.AuthorAssociation = strings.TrimSpace(ev.AuthorAssociation)
	if err := ev.validate(); err != nil {
		return Result{}, err
	}
	if ev.Action != "created" {
		deps.logf("ignoring comment %d: action %q is not created", ev.CommentID, ev.Action)
		return Result{Reason: "action"}, nil
	}
	if !allowedAssociation(ev.AuthorAssociation) {
		deps.logf("ignoring comment %d by %s: author association %q is not OWNER, MEMBER or COLLABORATOR", ev.CommentID, ev.Author, ev.AuthorAssociation)
		return Result{Reason: "unauthorized"}, nil
	}
	prompt, ok := ParseMention(ev.Body, deps.Trigger)
	if !ok {
		deps.logf("ignoring comment %d by %s: no @createcode or @cc mention with a prompt", ev.CommentID, ev.Author)
		return Result{Reason: "no-mention"}, nil
	}

	branch := strings.TrimSpace(ev.Branch)
	if branch == "" {
		d, err := github.PRView(ctx, deps.Runner, deps.Dir, ev.Repo, ev.Number)
		if err != nil {
			return Result{}, err
		}
		branch = d.HeadRefName
	}
	if branch == "" {
		return Result{}, fmt.Errorf("pull request #%d has no head branch", ev.Number)
	}

	// Claim the comment before any side effect: a redelivery must not start a
	// second run. A claimed run that fails is not retried automatically.
	claimed, err := deps.Store.Claim(ev.CommentID)
	if err != nil {
		return Result{}, fmt.Errorf("claim processed comment %d: %w", ev.CommentID, err)
	}
	if !claimed {
		deps.logf("ignoring comment %d: already processed", ev.CommentID)
		return Result{Reason: "duplicate"}, nil
	}

	name := fmt.Sprintf("gh-%d-%d", ev.Number, ev.CommentID)
	wt, err := deps.Worktree(ctx, deps.RepoRoot, name, ev)
	if err != nil {
		return Result{}, fmt.Errorf("prepare worktree: %w", err)
	}
	reply, err := deps.Agent(ctx, wt, prompt)
	if err != nil {
		return Result{}, fmt.Errorf("agent run: %w", err)
	}
	reply = strings.TrimSpace(reply)
	if reply == "" {
		reply = "(agent returned no summary)"
	}
	if err := postComment(ctx, deps, ev, commentBody(ev, reply)); err != nil {
		return Result{}, err
	}
	deps.logf("handled comment %d: PR #%d, worktree %s", ev.CommentID, ev.Number, wt)
	return Result{Handled: true, Branch: branch, Worktree: wt, Reply: reply}, nil
}

// postComment writes the body to a temp file and passes it with --body-file.
// A long summary would otherwise exceed the Windows command-line limit.
func postComment(ctx context.Context, deps Deps, ev Event, body string) error {
	f, err := os.CreateTemp("", "createcode-comment-*.md")
	if err != nil {
		return fmt.Errorf("write PR comment: %w", err)
	}
	path := f.Name()
	defer os.Remove(path)
	if _, err := f.WriteString(body); err != nil {
		f.Close()
		return fmt.Errorf("write PR comment: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("write PR comment: %w", err)
	}
	out, err := deps.Runner(ctx, deps.Dir, "gh", "pr", "comment", strconv.Itoa(ev.Number), "--repo", ev.Repo, "--body-file", path)
	if err != nil {
		return fmt.Errorf("post PR comment: %s: %w", strings.TrimSpace(string(out)), err)
	}
	return nil
}

func (d Deps) validate() error {
	switch {
	case d.Runner == nil:
		return fmt.Errorf("githubflow: Runner is required")
	case strings.TrimSpace(d.Dir) == "":
		return fmt.Errorf("githubflow: Dir is required")
	case strings.TrimSpace(d.RepoRoot) == "":
		return fmt.Errorf("githubflow: RepoRoot is required")
	case d.Worktree == nil:
		return fmt.Errorf("githubflow: Worktree is required")
	case d.Agent == nil:
		return fmt.Errorf("githubflow: Agent is required")
	case d.Store == nil:
		return fmt.Errorf("githubflow: Store is required")
	}
	return nil
}

func (d Deps) logf(format string, args ...any) {
	if d.Log != nil {
		d.Log(format, args...)
	}
}

func allowedAssociation(a string) bool {
	switch strings.ToUpper(strings.TrimSpace(a)) {
	case "OWNER", "MEMBER", "COLLABORATOR":
		return true
	}
	return false
}

func commentBody(ev Event, reply string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Agent run for @%s", ev.Author)
	if ev.CommentURL != "" {
		fmt.Fprintf(&b, " (comment: %s)", ev.CommentURL)
	}
	b.WriteString("\n\n")
	reply = truncate(reply, commentBodyLimit-b.Len()-40)
	b.WriteString(reply)
	return b.String()
}

func truncate(s string, limit int) string {
	if limit < 0 {
		limit = 0
	}
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	const suffix = "\n\n(truncated)"
	if limit <= len(suffix) {
		return string(r[:limit])
	}
	return string(r[:limit-len(suffix)]) + suffix
}

// FileStore keeps claimed comment IDs in a JSON file so separate CLI
// invocations share the ledger.
type FileStore struct {
	Path string

	mu sync.Mutex
}

// NewFileStore returns a store backed by path.
func NewFileStore(path string) *FileStore {
	return &FileStore{Path: path}
}

// Claim atomically records the comment ID and reports whether this caller won.
// A lock file serializes the read-modify-write across processes; IDs are kept
// sorted and pruned to the newest maxProcessedIDs entries.
func (s *FileStore) Claim(commentID int64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o755); err != nil {
		return false, err
	}
	unlock, err := acquireLock(s.Path + ".lock")
	if err != nil {
		return false, err
	}
	defer unlock()
	ids, err := s.load()
	if err != nil {
		return false, err
	}
	for _, id := range ids {
		if id == commentID {
			return false, nil
		}
	}
	ids = append(ids, commentID)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	if len(ids) > maxProcessedIDs {
		ids = ids[len(ids)-maxProcessedIDs:]
	}
	data, err := json.MarshalIndent(struct {
		Processed []int64 `json:"processed"`
	}{ids}, "", "  ")
	if err != nil {
		return false, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.Path), "processed-*.json")
	if err != nil {
		return false, err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return false, err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return false, err
	}
	if err := os.Chmod(tmpName, processedFilePermissions); err != nil {
		os.Remove(tmpName)
		return false, err
	}
	if err := os.Rename(tmpName, s.Path); err != nil {
		os.Remove(tmpName)
		return false, err
	}
	return true, nil
}

const (
	lockWait    = 10 * time.Second
	lockStale   = 2 * time.Minute
	lockPollGap = 10 * time.Millisecond
)

// acquireLock creates path exclusively. Stale locks (a crashed process) are
// removed after lockStale. The returned func releases the lock.
func acquireLock(path string) (func(), error) {
	deadline := time.Now().Add(lockWait)
	for {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			f.Close()
			return func() { os.Remove(path) }, nil
		}
		if !os.IsExist(err) {
			return nil, err
		}
		if info, serr := os.Stat(path); serr == nil && time.Since(info.ModTime()) > lockStale {
			os.Remove(path)
			continue
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("timed out waiting for %s", path)
		}
		time.Sleep(lockPollGap)
	}
}

func (s *FileStore) load() ([]int64, error) {
	data, err := os.ReadFile(s.Path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var v struct {
		Processed []int64 `json:"processed"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, fmt.Errorf("parse %s: %w", s.Path, err)
	}
	return v.Processed, nil
}
