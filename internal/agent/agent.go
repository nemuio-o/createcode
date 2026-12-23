package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/nemuio-o/createcode/internal/approval"
	"github.com/nemuio-o/createcode/internal/denial"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/textutil"
	"github.com/nemuio-o/createcode/internal/tool"
)

type Completer interface {
	Chat(ctx context.Context, model string, messages []provider.Message, tools []provider.Tool) (*provider.ChatResponse, error)
}

var ErrGoalIncomplete = errors.New("goal completion condition was not met")

var ErrOutcomeUnknown = errors.New("tool outcome is unknown")

var errApprovalCancelled = errors.New("approval cancelled before tool execution")

const (
	retryBaseDelay          = time.Second
	retryRateLimitBaseDelay = 5 * time.Second
	retryMaxDelay           = 30 * time.Second
)

const MaxRetriesPerModel = 3

// transientRetryWaits are the pauses before each new try after a failure that may
// pass by itself: a lost connection, a server error.
var transientRetryWaits = [MaxRetriesPerModel]time.Duration{5 * time.Second, 5 * time.Second, 30 * time.Second}

func retryDelay(attempt int, err error) time.Duration {
	if errors.Is(err, provider.ErrRateLimited) || !provider.IsTransient(err) {
		return retryBackoff(attempt, errors.Is(err, provider.ErrRateLimited))
	}
	return transientRetryWaits[min(attempt, len(transientRetryWaits))-1]
}

func retryBackoff(attempt int, rateLimited bool) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	base := retryBaseDelay
	if rateLimited {
		base = retryRateLimitBaseDelay
	}
	delay := base
	for i := 1; i < attempt; i++ {
		if delay >= retryMaxDelay/2 {
			return retryMaxDelay
		}
		delay *= 2
	}
	if delay > retryMaxDelay {
		return retryMaxDelay
	}
	return delay
}

func waitRetry(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

type OptionCompleter interface {
	ChatWithOptions(ctx context.Context, model string, messages []provider.Message, tools []provider.Tool, opts provider.ChatOptions) (*provider.ChatResponse, error)
}

type StreamCompleter interface {
	ChatStreamResponse(ctx context.Context, model string, messages []provider.Message, tools []provider.Tool, opts provider.ChatOptions, onText func(string)) (*provider.ChatResponse, error)
}

type Ledger interface {
	Begin(ctx context.Context, sessionID string) (runID, leaseID string, err error)

	Adopt(ctx context.Context, runID string) (leaseID string, err error)
	Intent(ctx context.Context, runID, sessionID, tool string) (string, error)
	Outcome(ctx context.Context, intentID, outcome string) error
	Finish(ctx context.Context, runID, status string) error
}

type childRunLedger interface {
	BeginChild(ctx context.Context, sessionID, parentRunID string) (runID, leaseID string, err error)
}

type ownedRunPromptLedger interface {
	SetRunPromptOwned(ctx context.Context, runID, leaseID, prompt string) error
}

type leaseAwareLedger interface {
	FinishOwned(ctx context.Context, runID, leaseID, status string) error
}

type ownedIntentLedger interface {
	IntentOwned(ctx context.Context, runID, leaseID, sessionID, tool string) (string, error)
	OutcomeOwned(ctx context.Context, runID, leaseID, intentID, outcome string) error
}

type unknownRunLedger interface {
	MarkUnknownOwned(ctx context.Context, runID, leaseID string) error
}

type ownedRunResultLedger interface {
	SetRunResponseOwned(ctx context.Context, runID, leaseID, response string) error
	SetRunErrorOwned(ctx context.Context, runID, leaseID, errMsg string) error
}

type ownedRunProgressLedger interface {
	SetRunProgressOwned(ctx context.Context, runID, leaseID string, turns int, stopReason string) error
}

type Hooks interface {
	PreTool(ctx context.Context, tool string, args json.RawMessage) error
	PostTool(ctx context.Context, tool string, output string, isError bool)
}

const defaultMaxSteps = 25
const compactKeepRecent = 15
const unknownToolRepeatLimit = 3

const DefaultAutoContinueMax = 3

const StopNudgeLimit = "nudge-limit"

const (
	NudgeInjected = "injected"
	NudgeStopped  = "stopped"
)

const HarnessPrefix = "[harness]"

const HarnessContinuationNoGoal = HarnessPrefix + " Continue working toward the completion condition."

const IdleNudgePrompt = HarnessContinuationNoGoal

const (
	maxGoalRunes = 500
	maxStepRunes = 200
	maxToolRunes = 200
)

// RetryEvent tells that a model request failed and is sent again after Wait.
type RetryEvent struct {
	Attempt int    `json:"attempt"`
	Max     int    `json:"max"`
	WaitMs  int64  `json:"waitMs"`
	Error   string `json:"error"`
}

type NudgeEvent struct {
	Action string `json:"action"`
	Count  int    `json:"count"`
	Max    int    `json:"max"`
}

type Agent struct {
	client        Completer
	model         string
	primary       string
	system        string
	registry      *tool.Registry
	approver      approval.Approver
	ledger        Ledger
	hooks         Hooks
	sessionID     string
	adoptRunID    string
	parentRunID   string
	ownedRunID    string
	ownedLeaseID  string
	leaseID       string
	effort        string
	maxSteps      int
	history       []provider.Message
	newMessages   []provider.Message
	usedIn        int
	usedOut       int
	usageUnknown  bool
	budget        int
	shared        TokenBudget
	fallback      string
	triedFallback bool
	retries       int
	// transientRetries applies to failures that may pass by themselves. An explicit
	// retry count replaces it, so 0 still means "never send a request twice".
	transientRetries int
	retryObserver    func(RetryEvent)
	attempts         int
	compactLimit     int
	compactPct       float64
	compactWindow    int
	autoMaxTurns     int
	goal             string
	nextStep         func() string
	done             func(context.Context) bool
	nudge            bool
	nudgeMax         int
	nudgeRun         int
	nudgeSeq         int
	nudgeToolSeq     int
	toolSeq          int
	toolSummary      string
	nudgeHitLimit    bool
	nudgeEvents      []NudgeEvent
	nudgeObserver    func(NudgeEvent)
	streamHandler    func(string)
	streamed         bool
	turns            int
	stopReason       string
	mu               sync.Mutex
	inbox            []provider.Message
	running          bool
	lastCall         string
	repeatCount      int
	lastUnknown      string
	unknownCount     int
}

func (a *Agent) repeats(t tool.Tool, tc provider.ToolCall) bool {
	key := t.Name() + "\x00" + tc.Function.Arguments
	if key != a.lastCall {
		a.lastCall, a.repeatCount = key, 1
		return false
	}
	a.repeatCount++
	return a.repeatCount >= 3
}

func New(client Completer, model, system string, registry *tool.Registry, approver approval.Approver) *Agent {
	return &Agent{
		client: client, model: model, primary: model, system: system,
		registry: registry, approver: approver, maxSteps: defaultMaxSteps,
		compactPct: defaultCompactPct,
	}
}

func (a *Agent) specs() []provider.Tool {
	if a.registry == nil {
		return nil
	}
	all := a.registry.All()
	out := make([]provider.Tool, 0, len(all))
	for _, t := range all {
		out = append(out, provider.Tool{
			Type: "function",
			Function: provider.ToolFunction{
				Name:        t.Name(),
				Description: t.Description(),
				Parameters:  t.Parameters(),
			},
		})
	}
	return out
}

func (a *Agent) Run(ctx context.Context, prompt string) (string, error) {
	return a.RunMessage(ctx, provider.Message{Role: provider.RoleUser, Content: prompt})
}

func (a *Agent) RunMessage(ctx context.Context, user provider.Message) (string, error) {

	a.model = a.primary
	a.triedFallback = false
	a.attempts = 0
	a.usedIn, a.usedOut = 0, 0
	a.usageUnknown = false
	a.turns = 0
	a.stopReason = ""
	a.lastCall = ""
	a.repeatCount = 0
	a.lastUnknown = ""
	a.unknownCount = 0
	a.leaseID = ""
	a.nudgeRun = 0
	a.nudgeSeq = 0
	a.nudgeToolSeq = 0
	a.toolSeq = 0
	a.toolSummary = ""
	a.nudgeHitLimit = false
	a.nudgeEvents = nil
	a.streamed = false
	a.newMessages = nil

	a.mu.Lock()
	a.inbox = nil
	a.running = false
	a.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return "", err
	}
	if user.Role == "" {
		user.Role = provider.RoleUser
	}
	if strings.TrimSpace(user.Content) == "" && len(user.Parts) == 0 {
		return "", errors.New("empty prompt")
	}
	a.mu.Lock()
	a.running = true
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		pending := a.inbox
		a.inbox = nil
		a.running = false
		a.mu.Unlock()

		a.newMessages = append(a.newMessages, pending...)
	}()

	runID := a.ownedRunID
	if runID != "" {
		a.leaseID = a.ownedLeaseID
		a.ownedRunID = ""
		a.ownedLeaseID = ""
	}
	finish := func(runErr error) {
		if a.ledger == nil || runID == "" {
			return
		}
		status := "completed"
		if runErr != nil {
			status = "failed"
			if cause := context.Cause(ctx); cause != nil {

				if errors.Is(cause, context.Canceled) || errors.Is(cause, context.DeadlineExceeded) {
					status = "cancelled"
				}
			} else if errors.Is(runErr, context.Canceled) || errors.Is(runErr, context.DeadlineExceeded) {
				status = "cancelled"
			}
		}
		finishCtx := context.WithoutCancel(ctx)
		if owned, ok := a.ledger.(leaseAwareLedger); ok && a.leaseID != "" {
			_ = owned.FinishOwned(finishCtx, runID, a.leaseID, status)
			return
		}
		_ = a.ledger.Finish(finishCtx, runID, status)
	}
	recordResult := func(runErr *error, reply string) {
		if a.ledger == nil || runID == "" || a.leaseID == "" {
			return
		}
		owned, ok := a.ledger.(ownedRunResultLedger)
		if !ok {
			return
		}
		var resultErr error
		if *runErr != nil {
			resultErr = owned.SetRunErrorOwned(context.WithoutCancel(ctx), runID, a.leaseID, (*runErr).Error())
		} else {
			resultErr = owned.SetRunResponseOwned(context.WithoutCancel(ctx), runID, a.leaseID, reply)
		}
		if resultErr != nil {
			if *runErr == nil {
				*runErr = fmt.Errorf("record run result: %w", resultErr)
			} else {
				*runErr = errors.Join(*runErr, fmt.Errorf("record run result: %w", resultErr))
			}
		}
	}
	recordProgress := func() {
		if a.ledger == nil || runID == "" || a.leaseID == "" {
			return
		}
		owned, ok := a.ledger.(ownedRunProgressLedger)
		if !ok {
			return
		}
		_ = owned.SetRunProgressOwned(context.WithoutCancel(ctx), runID, a.leaseID, a.turns, a.stopReason)
	}
	if a.adoptRunID != "" {
		if a.ledger == nil {
			return "", errors.New("cannot adopt a run without a ledger")
		}

		leaseID, err := a.ledger.Adopt(ctx, a.adoptRunID)
		if err != nil {
			return "", fmt.Errorf("adopt run %q: %w", a.adoptRunID, err)
		}
		runID = a.adoptRunID
		a.leaseID = leaseID
		a.adoptRunID = ""
	}
	if a.ledger != nil && runID == "" && a.sessionID != "" {
		var id, leaseID string
		var err error
		childRun := false
		if a.parentRunID != "" {
			if child, ok := a.ledger.(childRunLedger); ok {
				id, leaseID, err = child.BeginChild(ctx, a.sessionID, a.parentRunID)
				childRun = err == nil
			} else {
				err = fmt.Errorf("ledger cannot create child run for %q", a.parentRunID)
			}
		} else {
			id, leaseID, err = a.ledger.Begin(ctx, a.sessionID)
		}
		if err == nil {
			runID = id
			a.leaseID = leaseID
			if childRun {
				if recorder, ok := a.ledger.(ownedRunPromptLedger); ok {
					if promptErr := recorder.SetRunPromptOwned(context.WithoutCancel(ctx), runID, leaseID, user.Content); promptErr != nil {
						runErr := fmt.Errorf("record child run prompt: %w", promptErr)
						recordResult(&runErr, "")
						finish(runErr)
						return "", runErr
					}
				}
			}
		} else {
			return "", fmt.Errorf("begin ledger run: %w", err)
		}
	}
	if err := a.compactFor(ctx, estimateMessageTokens(user)); err != nil {
		a.stopReason = stopReasonForError(ctx, err)
		recordResult(&err, "")
		recordProgress()
		finish(err)
		return "", err
	}
	reply, err := a.loop(ctx, user, runID)

	a.mu.Lock()
	a.running = false
	a.mu.Unlock()
	if err != nil && a.stopReason == "" {
		a.stopReason = stopReasonForError(ctx, err)
	}
	recordResult(&err, reply)
	recordProgress()
	finish(err)
	return reply, err
}

func (a *Agent) loop(ctx context.Context, user provider.Message, runID string) (string, error) {
	messages := make([]provider.Message, 0, len(a.history)+2)
	if a.system != "" {
		messages = append(messages, provider.Message{Role: provider.RoleSystem, Content: a.system})
	}
	messages = append(messages, a.history...)
	messages = append(messages, user)
	a.newMessages = append(a.newMessages, user)

	specs := a.specs()
	continueWithInjected := func() bool {
		pending := a.drainInboxOrStopAccepting()
		if len(pending) == 0 {
			return false
		}
		messages = append(messages, pending...)
		a.newMessages = append(a.newMessages, pending...)

		a.nudgeRun = 0
		return true
	}
	toolSteps := 0
	appendSkippedToolResults := func(calls []provider.ToolCall, reason string) {
		for _, skipped := range calls {
			result := provider.Message{
				Role:       provider.RoleTool,
				ToolCallID: skipped.ID,
				Name:       skipped.Function.Name,
				Content:    "error: " + reason + "; tool call was not executed",
			}
			messages = append(messages, result)
			a.newMessages = append(a.newMessages, result)
		}
		a.history = stripSystem(messages)
	}
	for step := 0; step < a.maxSteps; step++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}

		if step > 0 {
			a.history = stripSystem(messages)
			if err := a.compactFor(ctx, 0); err != nil {
				return "", err
			}
			if len(a.history) > 0 {
				messages = messagesWithSystem(a.system, a.history)
			}
		}

		for _, m := range a.drainInbox() {
			messages = append(messages, m)
			a.newMessages = append(a.newMessages, m)
		}
		if a.budget > 0 && a.usedIn+a.usedOut >= a.budget {
			return "", fmt.Errorf("token budget exceeded: %d >= %d", a.usedIn+a.usedOut, a.budget)
		}
		if a.shared != nil {
			if err := a.shared.ReserveWait(ctx); err != nil {
				return "", err
			}
		}
		resp, err := a.chat(ctx, messages, specs)
		ok := err == nil && resp != nil
		if ok {

			a.attempts = 0

			a.usedIn += resp.Usage.PromptTokens
			a.usedOut += resp.Usage.CompletionTokens
		} else {

			a.usageUnknown = true
		}
		if a.shared != nil {
			if ok {
				a.shared.Settle(resp.Usage.PromptTokens+resp.Usage.CompletionTokens, true)
			} else {
				a.shared.Settle(0, false)
			}
		}

		if cerr := ctx.Err(); cerr != nil {
			return "", cerr
		}
		if err != nil {

			if a.budget > 0 && a.usageUnknown {
				return "", err
			}

			limit := a.retries
			if provider.IsTransient(err) {
				limit = max(limit, a.transientRetries)
			}
			if a.attempts < limit {
				a.attempts++
				delay := retryDelay(a.attempts, err)
				if a.retryObserver != nil {
					a.retryObserver(RetryEvent{Attempt: a.attempts, Max: limit, WaitMs: delay.Milliseconds(), Error: err.Error()})
				}
				if werr := waitRetry(ctx, delay); werr != nil {
					return "", fmt.Errorf("retry %d/%d cancelled while waiting %s for the next attempt: %w",
						a.attempts, limit, delay, werr)
				}
				continue
			}
			if a.fallback != "" && !a.triedFallback && a.model != a.fallback {
				a.triedFallback = true
				a.attempts = 0
				a.model = a.fallback
				continue
			}
			return "", err
		}
		if resp == nil || len(resp.Choices) == 0 {
			return "", errors.New("empty response")
		}
		msg := resp.Choices[0].Message
		msg.Meta = assistantMeta(resp.Choices[0].FinishReason, messages)
		messages = append(messages, msg)
		a.newMessages = append(a.newMessages, msg)
		if len(msg.ToolCalls) == 0 {
			a.turns++
			a.history = stripSystem(messages)
			if a.done == nil {
				if !a.nudge || hasCompletionMarker(msg.Content) || asksQuestion(msg.Content) {
					if continueWithInjected() {
						continue
					}
					a.stopReason = "done"
					return msg.Content, nil
				}
				if a.nudgeRun >= a.nudgeMax {
					if continueWithInjected() {
						continue
					}
					a.nudgeHitLimit = true
					a.stopReason = StopNudgeLimit
					a.emitNudge(NudgeEvent{Action: NudgeStopped, Count: a.nudgeRun, Max: a.nudgeMax})
					return msg.Content, nil
				}
				a.nudgeRun++
				a.emitNudge(NudgeEvent{Action: NudgeInjected, Count: a.nudgeRun, Max: a.nudgeMax})
				user := provider.Message{Role: provider.RoleUser, Content: a.continuationText()}
				messages = append(messages, user)
				a.newMessages = append(a.newMessages, user)
				continue
			}
			if a.done(ctx) {
				if continueWithInjected() {
					continue
				}
				a.stopReason = "done"
				return msg.Content, nil
			}
			if a.turns >= a.autoMaxTurns {
				a.stopReason = "max-turns"
				return msg.Content, ErrGoalIncomplete
			}
			user := provider.Message{Role: provider.RoleUser, Content: a.continuationText()}
			messages = append(messages, user)
			a.newMessages = append(a.newMessages, user)
			continue
		}

		a.nudgeRun = 0
		for i, tc := range msg.ToolCalls {

			if cerr := ctx.Err(); cerr != nil {
				appendSkippedToolResults(msg.ToolCalls[i:], "run was cancelled")
				return "", cerr
			}
			if toolSteps >= a.maxSteps {
				stepErr := fmt.Errorf("exceeded %d tool steps", a.maxSteps)

				appendSkippedToolResults(msg.ToolCalls[i:], stepErr.Error())
				return "", stepErr
			}
			toolSteps++
			content, toolMeta, toolErr := a.runTool(ctx, tc, runID)

			content, _ = textutil.SanitizeToolOutput(content)
			result := provider.Message{
				Role:       provider.RoleTool,
				ToolCallID: tc.ID,
				Name:       tc.Function.Name,
				Content:    content,
				Meta:       toolMeta,
			}
			messages = append(messages, result)
			a.newMessages = append(a.newMessages, result)
			a.history = stripSystem(messages)
			a.toolSeq++
			a.toolSummary = summarizeToolResult(content)
			if toolErr != nil {
				return "", toolErr
			}
		}
	}
	return "", fmt.Errorf("exceeded %d agent turns", a.maxSteps)
}

func stopReasonForError(ctx context.Context, err error) string {
	if cause := context.Cause(ctx); cause != nil {
		if errors.Is(cause, context.Canceled) || errors.Is(cause, context.DeadlineExceeded) {
			return "cancelled"
		}

		return "wall-clock"
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "cancelled"
	}
	return "error"
}

func (a *Agent) runTool(ctx context.Context, tc provider.ToolCall, runID string) (string, *provider.MessageMeta, error) {
	if a.registry == nil {
		return "error: no tools available", nil, nil
	}
	t, ok := a.registry.Get(tc.Function.Name)
	if !ok {
		key := tc.Function.Name + "\x00" + tc.Function.Arguments
		if key == a.lastUnknown {
			a.unknownCount++
		} else {
			a.lastUnknown, a.unknownCount = key, 1
		}
		if a.unknownCount >= unknownToolRepeatLimit {
			return "", nil, fmt.Errorf("unknown tool %q repeated %d times", tc.Function.Name, a.unknownCount)
		}
		return fmt.Sprintf("error: unknown tool %q", tc.Function.Name), nil, nil
	}

	if d, ok := a.approver.(interface {
		DeniedCall(string, json.RawMessage) bool
	}); ok && d.DeniedCall(t.Name(), json.RawMessage(tc.Function.Arguments)) {
		return denial.Text(t.Name(), denial.Policy), nil, nil
	}

	var intentID string
	tracksSideEffects := false
	if sideEffectTool, ok := t.(interface{ TracksSideEffects() bool }); ok {
		tracksSideEffects = sideEffectTool.TracksSideEffects()
	}
	tracked := runID != "" && a.ledger != nil && (t.RequiresApproval() || t.Name() == "verify" || tracksSideEffects)
	if tracked {
		var err error
		if owned, ok := a.ledger.(ownedIntentLedger); ok && a.leaseID != "" {
			intentID, err = owned.IntentOwned(ctx, runID, a.leaseID, a.sessionID, t.Name())
		} else {
			intentID, err = a.ledger.Intent(ctx, runID, a.sessionID, t.Name())
		}
		if err != nil {
			return "error: tool intent could not be recorded: " + err.Error(), nil, nil
		}
	}
	if a.hooks != nil {
		if err := a.hooks.PreTool(ctx, t.Name(), json.RawMessage(tc.Function.Arguments)); err != nil {
			if tracked && intentID != "" {
				if outcomeErr := a.recordOutcome(ctx, runID, intentID, "error"); outcomeErr != nil {
					return "error: " + err.Error(), nil, a.markOutcomeUnknown(ctx, runID, outcomeErr)
				}
			}
			return "error: " + err.Error(), nil, nil
		}
	}
	if t.Name() == "task" && runID != "" {
		ctx = tool.WithParentRun(ctx, a.sessionID, runID)
	}
	outcome := "success"
	output, meta, toolErr := a.execTool(ctx, t, tc, &outcome)
	approvalCancelled := errors.Is(toolErr, errApprovalCancelled)
	if toolErr != nil && errors.Is(toolErr, tool.ErrOutcomeUnknown) {
		if unknownErr := a.markOutcomeUnknown(ctx, runID, toolErr); unknownErr != nil {
			return output, meta, unknownErr
		}
		return output, meta, fmt.Errorf("%w: %v", ErrOutcomeUnknown, toolErr)
	}
	if tracked && intentID != "" {
		outcomeCtx := ctx
		if approvalCancelled {
			outcomeCtx = context.WithoutCancel(ctx)
		}
		if outcomeErr := a.recordOutcome(outcomeCtx, runID, intentID, outcome); outcomeErr != nil {
			return output, meta, a.markOutcomeUnknown(ctx, runID, outcomeErr)
		}
	}
	if a.hooks != nil {
		hookCtx := ctx
		if approvalCancelled {
			hookCtx = context.WithoutCancel(ctx)
		}
		a.hooks.PostTool(hookCtx, t.Name(), output, outcome != "success")
	}
	if approvalCancelled {
		return output, meta, ctx.Err()
	}
	return output, meta, nil
}

func (a *Agent) recordOutcome(ctx context.Context, runID, intentID, outcome string) error {
	if owned, ok := a.ledger.(ownedIntentLedger); ok && a.leaseID != "" {
		return owned.OutcomeOwned(ctx, runID, a.leaseID, intentID, outcome)
	}
	return a.ledger.Outcome(ctx, intentID, outcome)
}

func (a *Agent) markOutcomeUnknown(ctx context.Context, runID string, outcomeErr error) error {
	unknownErr := fmt.Errorf("%w: %v", ErrOutcomeUnknown, outcomeErr)
	if unknown, ok := a.ledger.(unknownRunLedger); ok && a.leaseID != "" {
		if err := unknown.MarkUnknownOwned(context.WithoutCancel(ctx), runID, a.leaseID); err != nil {
			return errors.Join(unknownErr, fmt.Errorf("mark run unknown: %w", err))
		}
	}
	return unknownErr
}

func (a *Agent) execTool(ctx context.Context, t tool.Tool, tc provider.ToolCall, outcome *string) (string, *provider.MessageMeta, error) {
	needs := t.RequiresApproval()
	explicitAllow := false
	reasonCode := ""
	if needs {
		reasonCode = approval.ReasonToolRequiresApproval
	}
	if d, ok := a.approver.(interface {
		Decide(string, json.RawMessage) approval.Decision
	}); ok {
		switch d.Decide(t.Name(), json.RawMessage(tc.Function.Arguments)) {
		case approval.DecisionDeny:
			*outcome = "error"
			return denial.Text(t.Name(), denial.Policy), nil, nil
		case approval.DecisionAllow:
			needs, explicitAllow = false, true
		case approval.DecisionSandboxAllow:

			needs = false
		case approval.DecisionAsk:
			needs = true
			reasonCode = approval.ReasonExplicitPolicyAsk
		}
	}

	repeated := !explicitAllow && a.repeats(t, tc)
	if repeated && !needs {
		needs = true
		reasonCode = approval.ReasonRepeatedToolCall
	}
	if needs {
		if a.approver == nil {
			*outcome = "error"
			return denial.Text(t.Name(), denial.Unconfigured), nil, nil
		}
		var allowed bool
		var err error
		args := json.RawMessage(tc.Function.Arguments)
		if reasoned, ok := a.approver.(approval.ReasonedApprover); ok && reasonCode != "" {
			allowed, err = reasoned.ApproveWithReason(ctx, t.Name(), args, reasonCode)
		} else {
			allowed, err = a.approver.Approve(ctx, t.Name(), args)
		}
		if err != nil {
			*outcome = "error"
			if ctx.Err() != nil {
				return "error: approval failed: " + err.Error(), nil, fmt.Errorf("%w: %v", errApprovalCancelled, err)
			}
			return "error: approval failed: " + err.Error(), nil, nil
		}
		if !allowed {
			*outcome = "error"
			return denial.Text(t.Name(), denial.User), nil, nil
		}
	}
	res, err := t.Run(ctx, json.RawMessage(tc.Function.Arguments))
	if err != nil {
		*outcome = "error"
		return "error: " + err.Error(), nil, err
	}
	if res.IsError {
		*outcome = "error"
	}
	return res.Output, toolResultMeta(res), nil
}

func toolResultMeta(res tool.Result) *provider.MessageMeta {
	if !res.IsError && res.ExitCode == 0 {
		return nil
	}
	meta := &provider.MessageMeta{IsError: res.IsError}
	if res.ExitCode != 0 {
		code := res.ExitCode
		meta.ExitCode = &code
	}
	return meta
}

func assistantMeta(finishReason string, messages []provider.Message) *provider.MessageMeta {
	meta := &provider.MessageMeta{FinishReason: finishReason}
	if code := provider.NormalizeFinishReason(finishReason); code != "" {
		meta.Uncertain = append(meta.Uncertain, provider.UncertainReason{Code: code})
	}
	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]
		if m.Role != provider.RoleTool {
			break
		}
		if (m.Meta != nil && m.Meta.IsError) || (m.Meta != nil && m.Meta.ExitCode != nil && *m.Meta.ExitCode != 0) {
			meta.Uncertain = append(meta.Uncertain, provider.UncertainReason{Code: "tool_failed"})
			break
		}
	}
	if meta.FinishReason == "" && len(meta.Uncertain) == 0 {
		return nil
	}
	return meta
}

func stripSystem(messages []provider.Message) []provider.Message {
	out := make([]provider.Message, 0, len(messages))
	for _, m := range messages {
		if m.Role == provider.RoleSystem {
			continue
		}
		out = append(out, m)
	}
	return out
}

func messagesWithSystem(system string, history []provider.Message) []provider.Message {
	messages := make([]provider.Message, 0, len(history)+1)
	if system != "" {
		messages = append(messages, provider.Message{Role: provider.RoleSystem, Content: system})
	}
	return append(messages, history...)
}

func (a *Agent) History() []provider.Message { return append([]provider.Message(nil), a.history...) }

func (a *Agent) NewMessages() []provider.Message {
	return append([]provider.Message(nil), a.newMessages...)
}

func (a *Agent) SetHistory(msgs []provider.Message) {
	a.history = append([]provider.Message(nil), msgs...)
}

func (a *Agent) chat(ctx context.Context, messages []provider.Message, specs []provider.Tool) (*provider.ChatResponse, error) {
	if a.streamHandler != nil {
		if sc, ok := a.client.(StreamCompleter); ok {
			handler := a.streamHandler
			sent := false
			return sc.ChatStreamResponse(ctx, a.model, messages, specs, provider.ChatOptions{Effort: a.effort}, func(text string) {
				if text == "" {
					return
				}
				if !sent {
					sent = true
					if a.streamed {

						handler("\n")
					}
					a.streamed = true
				}
				handler(text)
			})
		}
	}
	return a.chatNoStream(ctx, messages, specs)
}

func (a *Agent) chatNoStream(ctx context.Context, messages []provider.Message, specs []provider.Tool) (*provider.ChatResponse, error) {
	if oc, ok := a.client.(OptionCompleter); ok {
		return oc.ChatWithOptions(ctx, a.model, messages, specs, provider.ChatOptions{Effort: a.effort})
	}
	return a.client.Chat(ctx, a.model, messages, specs)
}

func (a *Agent) SetStreamHandler(fn func(text string)) { a.streamHandler = fn }

func (a *Agent) SetEffort(effort string) { a.effort = effort }

func (a *Agent) SetModel(model string) { a.model = strings.TrimSpace(model) }

func (a *Agent) Model() string { return a.model }

func (a *Agent) CompactNow(ctx context.Context) error { return a.compact(ctx) }

func (a *Agent) SetLedger(ledger Ledger, sessionID string) {
	a.ledger = ledger
	a.sessionID = sessionID
}

func (a *Agent) SetAdoptRunID(runID string) { a.adoptRunID = runID }

func (a *Agent) SetRunOwnership(runID, leaseID string) {
	a.ownedRunID = runID
	a.ownedLeaseID = leaseID
}

func (a *Agent) SetParentRunID(runID string) { a.parentRunID = runID }

func (a *Agent) SetHooks(h Hooks) { a.hooks = h }

func (a *Agent) Inject(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.running {
		return false
	}
	a.inbox = append(a.inbox, provider.Message{Role: provider.RoleUser, Content: text})
	return true
}

func (a *Agent) Pending() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.inbox)
}

func (a *Agent) PendingTexts() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.inbox) == 0 {
		return nil
	}
	out := make([]string, len(a.inbox))
	for i, msg := range a.inbox {
		out[i] = msg.Content
	}
	return out
}

func (a *Agent) drainInbox() []provider.Message {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.inbox) == 0 {
		return nil
	}
	msgs := a.inbox
	a.inbox = nil
	return msgs
}

func (a *Agent) drainInboxOrStopAccepting() []provider.Message {
	a.mu.Lock()
	defer a.mu.Unlock()
	msgs := a.inbox
	a.inbox = nil
	if len(msgs) == 0 {
		a.running = false
	}
	return msgs
}

func (a *Agent) Usage() (in, out int) { return a.usedIn, a.usedOut }

func (a *Agent) UsageUnknown() bool { return a.usageUnknown }

func (a *Agent) SetBudget(tokens int) { a.budget = tokens }

func (a *Agent) SetMaxSteps(n int) {
	if n > 0 {
		a.maxSteps = n
	}
}

func (a *Agent) SetAutoContinue(maxTurns int, _ string, done func(context.Context) bool) {
	if maxTurns < 1 {
		maxTurns = 1
	}
	a.autoMaxTurns = maxTurns
	a.done = done
}

func (a *Agent) SetGoal(goal string) { a.goal = strings.TrimSpace(goal) }

func (a *Agent) SetNextStep(fn func() string) { a.nextStep = fn }

func (a *Agent) SetAutoContinueNudge(enabled bool, max int) {
	if max < 1 {
		max = DefaultAutoContinueMax
	}
	a.nudge = enabled
	a.nudgeMax = max
}

func (a *Agent) SetNudgeObserver(fn func(NudgeEvent)) { a.nudgeObserver = fn }

func (a *Agent) NudgeEvents() []NudgeEvent {
	return append([]NudgeEvent(nil), a.nudgeEvents...)
}

func (a *Agent) NudgeLimitReached() bool { return a.nudgeHitLimit }

func hasCompletionMarker(reply string) bool {
	text := strings.TrimSpace(reply)
	if text == "" {
		return false
	}
	if strings.HasPrefix(strings.ToUpper(text), "DONE") {
		return true
	}
	return strings.HasPrefix(text, "完了")
}

func asksQuestion(reply string) bool {
	lines := strings.Split(strings.TrimSpace(reply), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		return strings.HasSuffix(line, "?") || strings.HasSuffix(line, "？")
	}
	return false
}

func HarnessContinuation(goal, nextStep string) string {
	g := oneLine(goal)
	if g == "" {
		return HarnessContinuationNoGoal
	}
	var b strings.Builder
	b.WriteString(HarnessPrefix)
	b.WriteString(" Continue working toward the current goal.\nGoal: ")
	b.WriteString(truncateRunes(g, maxGoalRunes))
	if s := truncateRunes(oneLine(nextStep), maxStepRunes); s != "" {
		b.WriteString("\nRemaining steps: ")
		b.WriteString(s)
	}
	return b.String()
}

func (a *Agent) continuationText() string {
	var step string
	if a.nextStep != nil {
		step = a.nextStep()
	}
	text := HarnessContinuation(a.goal, step)
	if a.nudgeSeq > 0 {
		text += "\n"
		if a.toolSeq > a.nudgeToolSeq && a.toolSummary != "" {
			text += "Progress since the previous nudge: " + truncateRunes(a.toolSummary, maxToolRunes)
		} else {
			text += fmt.Sprintf("Progress since the previous nudge: no new tool result (attempt %d); take a different concrete action.", a.nudgeSeq+1)
		}
	}
	a.nudgeSeq++
	a.nudgeToolSeq = a.toolSeq
	return text
}

func summarizeToolResult(content string) string {
	return truncateRunes(oneLine(content), maxToolRunes)
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

// RetryTransient turns on the default retries for failures that may pass by themselves.
func (a *Agent) RetryTransient() { a.transientRetries = MaxRetriesPerModel }

func (a *Agent) SetRetryObserver(fn func(RetryEvent)) { a.retryObserver = fn }

func (a *Agent) emitNudge(e NudgeEvent) {
	a.nudgeEvents = append(a.nudgeEvents, e)
	if a.nudgeObserver != nil {
		a.nudgeObserver(e)
	}
}

func (a *Agent) Turns() int { return a.turns }

func (a *Agent) StopReason() string { return a.stopReason }

type TokenBudget interface {
	ReserveWait(ctx context.Context) error
	Settle(tokens int, known bool)
}

func (a *Agent) SetSharedBudget(b TokenBudget) { a.shared = b }

func (a *Agent) SetFallback(model string) { a.fallback = model }

func (a *Agent) SetRetries(n int) {
	if n < 0 {
		n = 0
	}
	if n > MaxRetriesPerModel {
		n = MaxRetriesPerModel
	}
	a.retries = n
	a.transientRetries = 0
}

func (a *Agent) SetCompact(limit int) { a.compactLimit = limit }

func (a *Agent) compact(ctx context.Context) error {
	return a.compactFor(ctx, 0)
}

func (a *Agent) compactFor(ctx context.Context, extraTokens int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	countThreshold := a.compactLimit
	if countThreshold < compactKeepRecent+1 {
		countThreshold = compactKeepRecent + 1
	}
	countExceeded := a.compactLimit > 0 && len(a.history) > countThreshold
	tokenExceeded := false
	tokenLimit := 0
	if a.compactPct > 0 {
		window := a.contextWindow()
		tokenLimit = int(float64(window) * a.compactPct)
		if tokenLimit > 0 && estimateMessagesTokens(a.history)+extraTokens >= tokenLimit {
			tokenExceeded = true
		}
	}
	if !countExceeded && !tokenExceeded {
		return nil
	}
	if a.budget > 0 && a.usedIn+a.usedOut >= a.budget {
		return nil
	}

	targetTokens := 0
	if tokenExceeded {
		targetTokens = tokenLimit / 2
		if targetTokens < 1 {
			targetTokens = 1
		}
	}
	cut := compactionCut(a.history, countExceeded, targetTokens)
	if cut <= 0 {
		return nil
	}
	if pc, ok := a.hooks.(interface {
		PreCompact(context.Context, string)
	}); ok {
		pc.PreCompact(ctx, "auto")
	}
	old := a.history[:cut]
	recent := a.history[cut:]

	var sb strings.Builder
	for _, m := range old {
		sb.WriteString(string(m.Role))
		sb.WriteString(": ")
		sb.WriteString(m.Content)
		for _, tc := range m.ToolCalls {
			sb.WriteString("\n  tool call ")
			sb.WriteString(tc.Function.Name)
			sb.WriteString(": ")
			sb.WriteString(tc.Function.Arguments)
		}
		sb.WriteString("\n")
	}
	prompt := "Summarize the conversation below concisely, preserving decisions, file paths and facts needed to continue:\n\n" + sb.String()
	if a.shared != nil {
		if err := a.shared.ReserveWait(ctx); err != nil {
			if cerr := ctx.Err(); cerr != nil {
				return cerr
			}
			return nil
		}
	}
	resp, err := a.chatNoStream(ctx, []provider.Message{{Role: provider.RoleUser, Content: prompt}}, nil)
	ok := err == nil && resp != nil
	if ok {

		a.usedIn += resp.Usage.PromptTokens
		a.usedOut += resp.Usage.CompletionTokens
	} else {

		a.usageUnknown = true
	}
	if a.shared != nil {
		if ok {
			a.shared.Settle(resp.Usage.PromptTokens+resp.Usage.CompletionTokens, true)
		} else {
			a.shared.Settle(0, false)
		}
	}
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		return nil
	}
	if resp == nil || len(resp.Choices) == 0 {
		return nil
	}

	if cerr := ctx.Err(); cerr != nil {
		return cerr
	}
	summary := resp.Choices[0].Message.Content
	a.history = append([]provider.Message{{Role: provider.RoleAssistant, Content: "[summary of earlier conversation] " + summary}}, recent...)
	return nil
}

func compactionCut(history []provider.Message, countExceeded bool, targetTokens int) int {
	if len(history) < 2 {
		return 0
	}
	keepAtMost := len(history) - compactKeepRecent
	if keepAtMost < 1 {
		keepAtMost = 1
	}
	pending := make(map[string]struct{})
	for i, message := range history {
		if message.Role == provider.RoleAssistant {
			for _, call := range message.ToolCalls {
				pending[call.ID] = struct{}{}
			}
		} else if message.Role == provider.RoleTool {
			delete(pending, message.ToolCallID)
		}
		if len(pending) != 0 {
			continue
		}
		cut := i + 1
		if cut == len(history) {

			if !countExceeded && targetTokens > 0 {
				return cut
			}
			continue
		}
		if countExceeded && cut >= keepAtMost {
			return cut
		}
		if targetTokens > 0 && estimateMessagesTokens(history[cut:]) <= targetTokens {
			return cut
		}
	}
	return 0
}
