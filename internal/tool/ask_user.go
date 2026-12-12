package tool

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"
)

const MaxAskQuestions = 4

var (
	ErrAskUnavailable = errors.New("ask_user is unavailable in this mode")
	ErrAskTimeout     = errors.New("ask_user timed out")
)

const askUnavailableDetail = "no answer channel is attached to this run: interactive runs read stdin and serve runs use GET /api/v1/questions; scheduled, parallel and CLI queue workers without serve have no question endpoint"

type QuestionOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type Question struct {
	Question    string           `json:"question"`
	Header      string           `json:"header,omitempty"`
	Options     []QuestionOption `json:"options,omitempty"`
	AllowCustom bool             `json:"allow_custom,omitempty"`
	MultiSelect bool             `json:"multi_select,omitempty"`
}

type Asker interface {
	Ask(ctx context.Context, session string, questions []Question) ([][]string, error)
}

type AskOptions struct {
	Asker   Asker
	Session string
	Timeout time.Duration
}

type askOptionsKey struct{}

func WithAsk(ctx context.Context, opts AskOptions) context.Context {
	return context.WithValue(ctx, askOptionsKey{}, opts)
}

func AskOptionsFromContext(ctx context.Context) (AskOptions, bool) {
	opts, ok := ctx.Value(askOptionsKey{}).(AskOptions)
	return opts, ok
}

type AskTool struct {
	WS *Workspace

	Asker   Asker
	Session string

	Timeout time.Duration
}

func (AskTool) Name() string { return "ask_user" }
func (AskTool) Description() string {
	return "Ask the user one to four questions with selectable options. Each question has options and/or allow_custom; multi_select allows more than one label (default is exactly one). Returns {answers: [[label...]]}. Unavailable without an interactive or pending-answer channel."
}
func (AskTool) RequiresApproval() bool { return false }
func (AskTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"questions":{"type":"array","minItems":1,"maxItems":4,"items":{"type":"object","properties":{"question":{"type":"string"},"header":{"type":"string"},"options":{"type":"array","items":{"type":"object","properties":{"label":{"type":"string"},"description":{"type":"string"}},"required":["label"]}},"allow_custom":{"type":"boolean"},"multi_select":{"type":"boolean","description":"Allow more than one label. Default false: exactly one label."}},"required":["question"]}}},"required":["questions"]}`)
}

func (t AskTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Questions []Question `json:"questions"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return Result{}, err
	}
	questions, err := NormalizeQuestions(a.Questions)
	if err != nil {
		return Result{}, err
	}
	opts, _ := AskOptionsFromContext(ctx)
	asker := t.Asker
	if asker == nil {
		asker = opts.Asker
	}
	session := t.Session
	if session == "" {
		session = opts.Session
	}
	timeout := t.Timeout
	if timeout <= 0 {
		timeout = opts.Timeout
	}
	if asker == nil {
		return Result{}, fmt.Errorf("%w: %s", ErrAskUnavailable, askUnavailableDetail)
	}
	askCtx := ctx
	if timeout > 0 {
		var cancel context.CancelFunc
		askCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	answers, err := asker.Ask(askCtx, session, questions)
	if err != nil {
		if timeout > 0 && errors.Is(err, context.DeadlineExceeded) {
			return Result{}, fmt.Errorf("%w after %s", ErrAskTimeout, timeout)
		}
		if errors.Is(err, context.Canceled) {
			return Result{}, fmt.Errorf("ask_user aborted: %w", err)
		}
		return Result{}, err
	}
	if err := ValidateAnswers(questions, answers); err != nil {
		return Result{}, err
	}
	payload, err := json.Marshal(map[string]any{"answers": answers})
	if err != nil {
		return Result{}, err
	}
	return Result{
		Title:    "ask_user",
		Output:   string(payload),
		Metadata: map[string]any{"answers": answers},
	}, nil
}

func NormalizeQuestions(in []Question) ([]Question, error) {
	if len(in) == 0 {
		return nil, errors.New("ask_user needs at least one question")
	}
	if len(in) > MaxAskQuestions {
		return nil, fmt.Errorf("ask_user accepts at most %d questions", MaxAskQuestions)
	}
	out := make([]Question, len(in))
	for i, q := range in {
		q.Question = strings.TrimSpace(q.Question)
		q.Header = strings.TrimSpace(q.Header)
		if q.Question == "" {
			return nil, fmt.Errorf("question %d is empty", i+1)
		}
		if len(q.Options) == 0 && !q.AllowCustom {
			return nil, fmt.Errorf("question %d needs options or allow_custom", i+1)
		}
		seen := make(map[string]bool, len(q.Options))
		options := make([]QuestionOption, len(q.Options))
		for j, opt := range q.Options {
			opt.Label = strings.TrimSpace(opt.Label)
			opt.Description = strings.TrimSpace(opt.Description)
			if opt.Label == "" {
				return nil, fmt.Errorf("question %d option %d has no label", i+1, j+1)
			}
			key := strings.ToLower(opt.Label)
			if seen[key] {
				return nil, fmt.Errorf("question %d repeats option %q", i+1, opt.Label)
			}
			seen[key] = true
			options[j] = opt
		}
		q.Options = options
		out[i] = q
	}
	return out, nil
}

func ValidateAnswers(questions []Question, answers [][]string) error {
	if len(answers) != len(questions) {
		return fmt.Errorf("ask_user got %d answer groups for %d questions", len(answers), len(questions))
	}
	for i, labels := range answers {
		if len(labels) == 0 {
			return fmt.Errorf("question %d has no answer", i+1)
		}
		q := questions[i]
		if !q.MultiSelect && len(labels) > 1 {
			return fmt.Errorf("question %d accepts one answer but got %d", i+1, len(labels))
		}
		for _, label := range labels {
			label = strings.TrimSpace(label)
			if label == "" {
				return fmt.Errorf("question %d has an empty answer", i+1)
			}
			if q.AllowCustom {
				continue
			}
			if !hasOption(q, label) {
				return fmt.Errorf("question %d has no option %q", i+1, label)
			}
		}
	}
	return nil
}

func hasOption(q Question, label string) bool {
	for _, opt := range q.Options {
		if strings.EqualFold(opt.Label, strings.TrimSpace(label)) {
			return true
		}
	}
	return false
}

type CLIAsker struct {
	In  io.Reader
	Out io.Writer
	mu  sync.Mutex

	once     sync.Once
	requests chan scanRequest
}

type scanRequest struct {
	ctx    context.Context
	result chan scanResult
}

func (a *CLIAsker) Ask(ctx context.Context, _ string, questions []Question) ([][]string, error) {
	if a == nil || a.In == nil {
		return nil, ErrAskUnavailable
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	out := a.Out
	if out == nil {
		out = io.Discard
	}
	answers := make([][]string, 0, len(questions))
	for i, q := range questions {
		fmt.Fprintf(out, "\n[%d/%d] %s\n", i+1, len(questions), terminalText(q.Question))
		if q.Header != "" {
			fmt.Fprintf(out, "  (%s)\n", terminalText(q.Header))
		}
		for j, opt := range q.Options {
			if opt.Description != "" {
				fmt.Fprintf(out, "  %d) %s - %s\n", j+1, terminalText(opt.Label), terminalText(opt.Description))
			} else {
				fmt.Fprintf(out, "  %d) %s\n", j+1, terminalText(opt.Label))
			}
		}
		hint := "choose a number"
		if q.MultiSelect {
			hint = "choose numbers comma-separated"
		}
		if q.AllowCustom {
			hint += " or type an answer"
		}
		for {
			fmt.Fprintf(out, "> ")
			line, err := a.readLine(ctx)
			if err != nil {
				return nil, err
			}
			labels, err := parseCLIAnswer(line, q)
			if err != nil {
				fmt.Fprintf(out, "  %v (%s)\n", err, hint)
				continue
			}
			answers = append(answers, labels)
			break
		}
	}
	return answers, nil
}

type scanResult struct {
	line string
	err  error
}

func (a *CLIAsker) startReader() {
	a.once.Do(func() {
		a.requests = make(chan scanRequest)
		go func() {
			sc := bufio.NewScanner(a.In)
			sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
			var terminal error
			for req := range a.requests {
				res := scanResult{err: terminal}
				if terminal == nil {
					if sc.Scan() {
						res = scanResult{line: sc.Text()}
					} else {
						terminal = sc.Err()
						if terminal == nil {
							terminal = io.EOF
						}
						res = scanResult{err: terminal}
					}
				}
				req.result <- res
			}
		}()
	})
}

func (a *CLIAsker) readLine(ctx context.Context) (string, error) {
	a.startReader()
	req := scanRequest{ctx: ctx, result: make(chan scanResult, 1)}
	select {
	case a.requests <- req:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	select {
	case r := <-req.result:
		return r.line, r.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func parseCLIAnswer(line string, q Question) ([]string, error) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return nil, errors.New("empty answer")
	}
	parts := strings.Split(trimmed, ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]bool, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		var label string
		if n, err := strconv.Atoi(part); err == nil {
			if n < 1 || n > len(q.Options) {
				return nil, fmt.Errorf("no option %d", n)
			}
			label = q.Options[n-1].Label
		} else if opt, ok := matchOption(q, part); ok {
			label = opt
		} else if q.AllowCustom {
			label = part
		} else {
			return nil, fmt.Errorf("no option %q", part)
		}
		if !seen[strings.ToLower(label)] {
			seen[strings.ToLower(label)] = true
			out = append(out, label)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("empty answer")
	}
	if !q.MultiSelect && len(out) > 1 {
		return nil, errors.New("choose one answer")
	}
	return out, nil
}

func matchOption(q Question, text string) (string, bool) {
	for _, opt := range q.Options {
		if strings.EqualFold(opt.Label, text) {
			return opt.Label, true
		}
	}
	return "", false
}

func terminalText(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
}
