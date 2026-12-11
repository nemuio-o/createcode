// Package agent holds the conversation loop.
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

// ErrGoalIncomplete distinguishes a bounded quality-gate stop from a provider
// or tool failure. The run is terminal, but it must not be reported as success.
var ErrGoalIncomplete = errors.New("goal completion condition was not met")

// ErrOutcomeUnknown prevents a tool whose physical result cannot be recorded
// from being reported as an ordinary completed or failed operation.
var ErrOutcomeUnknown = errors.New("tool outcome is unknown")

// errApprovalCancelled identifies cancellation while the approval prompt was
// pending. The tool has not started, so its intent has a known no-execution
// outcome even though the Run context is cancelled.
var errApprovalCancelled = errors.New("approval cancelled before tool execution")

const (
	retryBaseDelay          = time.Second
	retryRateLimitBaseDelay = 5 * time.Second
	retryMaxDelay           = 30 * time.Second
)

// MaxRetriesPerModel caps the number of repeated requests after the first
// failure for each model in a run. A configured fallback model is still tried
// once after the primary model's retry budget is exhausted.
const MaxRetriesPerModel = 3

// retryBackoff returns the wait before the next attempt. Rate-limit responses
// start higher because retrying them immediately tends to extend the limit.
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

// waitRetry waits for delay but returns immediately when the run is stopped.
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

// OptionCompleter is an optional extension of Completer that accepts per-call
// options (e.g. reasoning effort). The agent uses it when the client implements
// it and otherwise falls back to Completer.Chat, so Completer stays unchanged.
type OptionCompleter interface {
	ChatWithOptions(ctx context.Context, model string, messages []provider.Message, tools []provider.Tool, opts provider.ChatOptions) (*provider.ChatResponse, error)
}

// StreamCompleter is an optional extension of Completer that streams content
// deltas while accumulating the same response ChatWithOptions returns. The
// agent uses it only while a stream handler is installed.
type StreamCompleter interface {
	ChatStreamResponse(ctx context.Context, model string, messages []provider.Message, tools []provider.Tool, opts provider.ChatOptions, onText func(string)) (*provider.ChatResponse, error)
}

// Ledger records a run and its side-effecting tool intents (crash recovery).
type Ledger interface {
	Begin(ctx context.Context, sessionID string) (runID, leaseID string, err error)
	// Adopt transitions an already-admitted (pending) run to running and takes
	// a lease, so the HTTP path can hand the agent a pre-created run id instead
	// of creating a second run row.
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

// Hooks run user-configured commands around tool execution.
type Hooks interface {
	PreTool(ctx context.Context, tool string, args json.RawMessage) error
	PostTool(ctx context.Context, tool string, output string, isError bool)
}

const defaultMaxSteps = 25
const compactKeepRecent = 15
const unknownToolRepeatLimit = 3

// DefaultAutoContinueMax bounds consecutive idle-auto-continue nudges when the
// caller does not set an explicit limit.
const DefaultAutoContinueMax = 3

// StopNudgeLimit is the stop reason recorded when the idle auto-continue nudge
// budget is exhausted.
const StopNudgeLimit = "nudge-limit"

// Nudge actions reported through NudgeEvent.
const (
	NudgeInjected = "injected"
	NudgeStopped  = "stopped"
)

// HarnessPrefix marks a message as originating from the harness rather than
// from the user's task. It keeps an injected continuation from being mistaken
// for part of the goal.
const HarnessPrefix = "[harness]"

// HarnessContinuationNoGoal is the continuation message when the caller has not
// supplied a goal.
const HarnessContinuationNoGoal = HarnessPrefix + " Continue working toward the completion condition."

// IdleNudgePrompt asks the model to resume work after a turn that ended without
// declaring completion. It is the goal-less form of the harness continuation.
const IdleNudgePrompt = HarnessContinuationNoGoal

const (
	maxGoalRunes = 500
	maxStepRunes = 200
	maxToolRunes = 200
)

// NudgeEvent describes one idle auto-continue decision: an injected prompt or
// the stop that follows when the consecutive-nudge limit is reached.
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
	attempts      int
	compactLimit  int
	compactPct    float64
	compactWindow int
	autoMaxTurns  int
	goal          string
	nextStep      func() string
	done          func(context.Context) bool
	nudge         bool
	nudgeMax      int
	nudgeRun      int
	nudgeSeq      int
	nudgeToolSeq  int
	toolSeq       int
	toolSummary   string
	nudgeHitLimit bool
	nudgeEvents   []NudgeEvent
	nudgeObserver func(NudgeEvent)
	streamHandler func(string)
	streamed      bool
	turns         int
	stopReason    string
	mu            sync.Mutex
	inbox         []provider.Message
	running       bool
	lastCall      string
	repeatCount   int
	lastUnknown   string
	unknownCount  int
}

// repeats grows a per-agent counter for consecutive identical tool calls and
// reports true from the third one onward (doom-loop escalation).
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

// Run sends the prompt, executes any tool calls, and returns the final reply.
// Only the messages produced by this run are reported by NewMessages().
func (a *Agent) Run(ctx context.Context, prompt string) (string, error) {
	return a.RunMessage(ctx, provider.Message{Role: provider.RoleUser, Content: prompt})
}

// RunMessage is Run with a full provider message, so callers can attach
// multimodal content parts (text plus images).
func (a *Agent) RunMessage(ctx context.Context, user provider.Message) (string, error) {
	// Reset the per-run state FIRST so that a pre-cancelled run never reports the
	// previous run's usage or messages. a.history is conversation state and is
	// intentionally left intact.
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
	// Drop instructions injected during a previous run so they cannot leak in.
	a.mu.Lock()
	a.inbox = nil
	a.running = false
	a.mu.Unlock()

	// A run whose context is already done performs no API call, compaction or
	// tool execution.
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
		// If the Run ended before another model request could consume an
		// accepted instruction, keep it in the conversation record rather than
		// silently dropping it. It was not necessarily acted on; the caller must
		// inspect the saved Run before deciding what to do next.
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
				// A custom cause (for example the server's wall-clock limit) is
				// a failure, not an intentional cancellation.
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
		// The HTTP path admits a pending run and hands its id here: adopt it in
		// place of creating a second run row.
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
	// Stop accepting messages as soon as the loop has chosen its final outcome;
	// the server may need additional time to persist the Run result and clear its
	// live-run record. Requests in that interval must receive a conflict instead
	// of appearing accepted after the final model request.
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
		// A user instruction starts a fresh stretch of agent continuation.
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
		// Tool-heavy turns can outgrow the model window before RunMessage's
		// next-turn compaction point. Compact the live transcript between model
		// requests, after the first request's existing pre-run compaction.
		if step > 0 {
			a.history = stripSystem(messages)
			if err := a.compactFor(ctx, 0); err != nil {
				return "", err
			}
			if len(a.history) > 0 {
				messages = messagesWithSystem(a.system, a.history)
			}
		}
		// Instructions injected while the run is in progress join the
		// conversation as user messages before the next API call.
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
			// A successful response starts a fresh retry budget for the next
			// provider request in the same Agent run.
			a.attempts = 0
			// Record the actual usage before any cancellation early-return so the
			// local usage stays consistent with the shared budget.
			a.usedIn += resp.Usage.PromptTokens
			a.usedOut += resp.Usage.CompletionTokens
		} else {
			// The usage of this request is unknown; never disguise it as zero.
			a.usageUnknown = true
		}
		if a.shared != nil {
			if ok {
				a.shared.Settle(resp.Usage.PromptTokens+resp.Usage.CompletionTokens, true)
			} else {
				a.shared.Settle(0, false)
			}
		}
		// Check cancellation right after the response: never migrate to the
		// fallback model, or act on the reply, once the context is done.
		if cerr := ctx.Err(); cerr != nil {
			return "", cerr
		}
		if err != nil {
			// A finite standalone budget fails closed after unknown usage instead
			// of spending more on a fallback model.
			if a.budget > 0 && a.usageUnknown {
				return "", err
			}
			// Retry the current model up to a.retries times, then try the fallback
			// once. Default retries=0 keeps the existing single-fallback behavior.
			// The backoff is context-aware: a stop during the wait must return
			// immediately instead of sleeping until the next attempt.
			if a.attempts < a.retries {
				a.attempts++
				delay := retryBackoff(a.attempts, errors.Is(err, provider.ErrRateLimited))
				if werr := waitRetry(ctx, delay); werr != nil {
					return "", fmt.Errorf("retry %d/%d cancelled while waiting %s for the next attempt: %w",
						a.attempts, a.retries, delay, werr)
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
		// A tool call is progress; a later text-only stop starts a fresh run of
		// consecutive nudges.
		a.nudgeRun = 0
		for i, tc := range msg.ToolCalls {
			// Do not start a new tool once the context is done (including when an
			// earlier tool in the same batch triggered cancellation).
			if cerr := ctx.Err(); cerr != nil {
				appendSkippedToolResults(msg.ToolCalls[i:], "run was cancelled")
				return "", cerr
			}
			if toolSteps >= a.maxSteps {
				stepErr := fmt.Errorf("exceeded %d tool steps", a.maxSteps)
				// The provider may have returned a batch larger than the remaining
				// budget. Record non-executed results for every remaining call so the
				// persisted transcript remains valid and can be continued safely.
				appendSkippedToolResults(msg.ToolCalls[i:], stepErr.Error())
				return "", stepErr
			}
			toolSteps++
			content, toolMeta, toolErr := a.runTool(ctx, tc, runID)
			// Sanitize at the message boundary so stored/displayed tool output is
			// safe, while the raw tool result and audit paths remain untouched.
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
		// The only custom cause the harness installs is the wall-clock limit.
		return "wall-clock"
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "cancelled"
	}
	return "error"
}

// runTool executes one tool call. It returns the tool's output and, when the
// tool reported an error or a non-zero exit code, the metadata to store on the
// tool result message (nil otherwise).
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
	// A deny policy applies to every tool, including ones that do not otherwise
	// require approval (read/grep/glob/task/verify). It is checked with the call
	// arguments before the ledger and pre-hook so a denied tool records no intent
	// and fires no hook.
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
			// Boundary-tier call in sandbox mode: no prompt, but the
			// repeated-call guard below still applies.
			needs = false
		case approval.DecisionAsk:
			needs = true
			reasonCode = approval.ReasonExplicitPolicyAsk
		}
	}
	// An identical call repeated three times in a row is likely a loop: ask
	// again instead of silently repeating it, unless policy allowed the tool.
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

// toolResultMeta records a failed tool result: IsError, and the exit code when
// the tool reported a non-zero one. A successful result with no exit code needs
// no metadata, so this returns nil then.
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

// assistantMeta derives the uncertainty facts the server already knows about one
// assistant answer: the raw finish reason, a truncated/filtered code when the
// provider stopped early, and tool_failed when a tool in the same turn (the
// trailing run of tool results right before this answer) failed.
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

// NewMessages returns the messages produced by the most recent Run (for persistence).
func (a *Agent) NewMessages() []provider.Message {
	return append([]provider.Message(nil), a.newMessages...)
}

// SetHistory seeds the conversation (e.g. from a resumed session).
func (a *Agent) SetHistory(msgs []provider.Message) {
	a.history = append([]provider.Message(nil), msgs...)
}

// SetLedger enables crash-recovery recording for the given session.
// chat streams content through the installed handler when the client supports
// streaming; otherwise it calls the completer with the agent's effort when the
// client supports per-call options, or the plain Completer.Chat.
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
						// A new model request starts after tool calls or a
						// continuation: begin the next text block on its own line.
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

// chatNoStream is the non-streaming path. Compaction uses it so a summary is
// never rendered as assistant text in the interactive stream.
func (a *Agent) chatNoStream(ctx context.Context, messages []provider.Message, specs []provider.Tool) (*provider.ChatResponse, error) {
	if oc, ok := a.client.(OptionCompleter); ok {
		return oc.ChatWithOptions(ctx, a.model, messages, specs, provider.ChatOptions{Effort: a.effort})
	}
	return a.client.Chat(ctx, a.model, messages, specs)
}

// SetStreamHandler installs a callback that receives streamed assistant text.
// A nil handler restores the non-streaming path.
func (a *Agent) SetStreamHandler(fn func(text string)) { a.streamHandler = fn }

// SetEffort sets the reasoning-effort hint passed to option-aware clients.
func (a *Agent) SetEffort(effort string) { a.effort = effort }

// SetModel switches the model used by subsequent turns.
func (a *Agent) SetModel(model string) { a.model = strings.TrimSpace(model) }

// Model reports the model used by subsequent turns.
func (a *Agent) Model() string { return a.model }

// CompactNow compacts the conversation immediately.
func (a *Agent) CompactNow(ctx context.Context) error { return a.compact(ctx) }

func (a *Agent) SetLedger(ledger Ledger, sessionID string) {
	a.ledger = ledger
	a.sessionID = sessionID
}

// SetAdoptRunID makes the next run adopt an already-admitted run id (HTTP LRO)
// instead of creating a new run row via Begin.
func (a *Agent) SetAdoptRunID(runID string) { a.adoptRunID = runID }

// SetRunOwnership attaches an already-running ledger row to this Agent.
func (a *Agent) SetRunOwnership(runID, leaseID string) {
	a.ownedRunID = runID
	a.ownedLeaseID = leaseID
}

// SetParentRunID links a newly created run to a durable queue or orchestration run.
func (a *Agent) SetParentRunID(runID string) { a.parentRunID = runID }

// SetHooks enables user-configured pre/post tool hooks.
func (a *Agent) SetHooks(h Hooks) { a.hooks = h }

// Inject queues an instruction to be appended as a user message at the start of
// the next loop iteration. It accepts instructions only while a Run is active.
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

// Pending returns the number of injected instructions not yet consumed.
func (a *Agent) Pending() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.inbox)
}

// PendingTexts returns a copy of the queued (not yet consumed) injected
// instruction texts in order.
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

// drainInboxOrStopAccepting is used at a successful terminal response. Taking
// pending messages and closing the inbox under one lock prevents an injection
// from being accepted in the gap between a final-response check and Run exit.
// A non-empty inbox means the caller must make another model request first.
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

// Usage returns the tokens sent and received in the most recent Run.
func (a *Agent) Usage() (in, out int) { return a.usedIn, a.usedOut }

// UsageUnknown reports whether any API request in the most recent Run had
// unknown usage (an error or a missing response), so the token totals from
// Usage() are a lower bound, not an exact figure. 0 tokens is never reported as
// a substitute for unknown usage.
func (a *Agent) UsageUnknown() bool { return a.usageUnknown }

// SetBudget sets a per-run token-usage stop threshold (0 = unlimited). The
// agent stops admitting requests once reported usage reaches the threshold; a
// response admitted below it may still make the final usage exceed the limit.
func (a *Agent) SetBudget(tokens int) { a.budget = tokens }

// SetMaxSteps overrides the per-run limit for executed tool calls and agent
// turns. Values <= 0 are ignored so the agent default stays in force.
func (a *Agent) SetMaxSteps(n int) {
	if n > 0 {
		a.maxSteps = n
	}
}

// SetAutoContinue enables bounded continuation only when the completion
// evaluator says the current response is not sufficient. The continuation
// argument is retained for source compatibility; the injected text is built
// from the configured goal and carries the harness marker.
func (a *Agent) SetAutoContinue(maxTurns int, _ string, done func(context.Context) bool) {
	if maxTurns < 1 {
		maxTurns = 1
	}
	a.autoMaxTurns = maxTurns
	a.done = done
}

// SetGoal sets the task goal included in continuation nudges. A goal longer
// than 500 runes is truncated so the nudge stays compact.
func (a *Agent) SetGoal(goal string) { a.goal = strings.TrimSpace(goal) }

// SetNextStep supplies the next incomplete todo, when one is known, for the
// "Remaining steps" line of a continuation nudge. Returning an empty string
// omits the line.
func (a *Agent) SetNextStep(fn func() string) { a.nextStep = fn }

// SetAutoContinueNudge enables bounded idle auto-continue: a text-only turn
// that neither declares completion nor asks a question is followed by one nudge
// prompt, up to max consecutive nudges. It applies only when no goal-based
// auto-continue evaluator is configured. The default limit is
// DefaultAutoContinueMax.
func (a *Agent) SetAutoContinueNudge(enabled bool, max int) {
	if max < 1 {
		max = DefaultAutoContinueMax
	}
	a.nudge = enabled
	a.nudgeMax = max
}

// SetNudgeObserver registers a callback for each idle auto-continue decision.
func (a *Agent) SetNudgeObserver(fn func(NudgeEvent)) { a.nudgeObserver = fn }

// NudgeEvents returns the nudge decisions made in the most recent Run.
func (a *Agent) NudgeEvents() []NudgeEvent {
	return append([]NudgeEvent(nil), a.nudgeEvents...)
}

// NudgeLimitReached reports whether the most recent Run stopped because the
// consecutive-nudge limit was exhausted.
func (a *Agent) NudgeLimitReached() bool { return a.nudgeHitLimit }

// hasCompletionMarker reports whether a reply starts with a completion
// declaration. A missing marker is what makes an idle turn eligible for a nudge.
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

// asksQuestion reports whether the last non-empty line is a question, which is
// a wait for the user rather than an idle stop to nudge.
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

// HarnessContinuation builds the goal-aware continuation body used both by the
// agent loop and by callers that drive their own turn loop. With no goal it is
// exactly the goal-less harness message; the next-step line is only added when
// a goal and a non-empty next step are known.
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

// continuationText returns the next nudge text. Repeated nudges in one run add
// one line describing what changed since the previous nudge so the model does
// not receive an identical instruction twice.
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

// oneLine collapses arbitrary text into a single trimmed line.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// truncateRunes limits s to max runes without splitting a multibyte character.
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

func (a *Agent) emitNudge(e NudgeEvent) {
	a.nudgeEvents = append(a.nudgeEvents, e)
	if a.nudgeObserver != nil {
		a.nudgeObserver(e)
	}
}

// Turns returns the number of completed assistant response turns in the most
// recent Run.
func (a *Agent) Turns() int { return a.turns }

// StopReason returns the bounded loop result of the most recent Run.
func (a *Agent) StopReason() string { return a.stopReason }

// TokenBudget is a shared token budget across concurrent agents. ReserveWait is
// called immediately before an API request: it blocks while other in-flight
// requests temporarily fill the pool and returns an error only when the budget is
// definitively exceeded, when a finite budget has seen unknown usage, or when the
// context is done. Settle reports the tokens a request actually used; known=false
// means the usage could not be determined and must not be counted as zero.
type TokenBudget interface {
	ReserveWait(ctx context.Context) error
	Settle(tokens int, known bool)
}

// SetSharedBudget installs a shared budget enforced across concurrent agents.
// The agent reserves one request before every API call and settles the actual
// usage afterwards, so concurrent agents cannot each spend the whole budget.
func (a *Agent) SetSharedBudget(b TokenBudget) { a.shared = b }

// SetFallback sets a model to retry with once per run if the primary errors.
func (a *Agent) SetFallback(model string) { a.fallback = model }

// SetRetries sets how many times a failed request is retried on the current
// model before the fallback (if any) is used. Negative values are clamped to 0;
// the default 0 keeps the original single-fallback behavior.
func (a *Agent) SetRetries(n int) {
	if n < 0 {
		n = 0
	}
	if n > MaxRetriesPerModel {
		n = MaxRetriesPerModel
	}
	a.retries = n
}

// SetCompact enables history compaction: when the conversation exceeds limit
// messages, the oldest are summarized into one note (0 = disabled).
func (a *Agent) SetCompact(limit int) { a.compactLimit = limit }

// compact summarizes the oldest messages when the history is too long. It is
// best-effort (a failure leaves the history unchanged) EXCEPT for context
// cancellation, which is returned so Run does not treat it as success.
func (a *Agent) compact(ctx context.Context) error {
	return a.compactFor(ctx, 0)
}

// compactFor applies both the legacy message-count limit and the token-usage
// budget. extraTokens accounts for a prompt that is not in history yet.
func (a *Agent) compactFor(ctx context.Context, extraTokens int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	countThreshold := a.compactLimit
	if countThreshold < compactKeepRecent+1 {
		countThreshold = compactKeepRecent + 1 // include the replacement summary message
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
	// Tool-call turns have no new user-message boundary until the agent finishes.
	// Cut only at boundaries with no outstanding tool results, and choose enough
	// old context to make the next request meaningfully smaller.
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
			return nil // budget shortage: skip compaction (best-effort)
		}
	}
	resp, err := a.chatNoStream(ctx, []provider.Message{{Role: provider.RoleUser, Content: prompt}}, nil)
	ok := err == nil && resp != nil
	if ok {
		// Record the actual usage before any cancellation early-return so the
		// local usage stays consistent with the shared budget.
		a.usedIn += resp.Usage.PromptTokens
		a.usedOut += resp.Usage.CompletionTokens
	} else {
		// Compaction's usage is unknown; never count it as zero.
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
			return cerr // cancellation is not success
		}
		return nil // best-effort: leave history unchanged
	}
	if resp == nil || len(resp.Choices) == 0 {
		return nil
	}
	// Do not apply the summary once the context is done (usage is already
	// recorded above, but the history must stay unchanged on cancellation).
	if cerr := ctx.Err(); cerr != nil {
		return cerr
	}
	summary := resp.Choices[0].Message.Content
	a.history = append([]provider.Message{{Role: provider.RoleAssistant, Content: "[summary of earlier conversation] " + summary}}, recent...)
	return nil
}

// compactionCut returns the earliest safe prefix boundary that leaves the
// requested number of recent messages or fits targetTokens. A boundary is safe
// only after every assistant tool call in the prefix has a corresponding tool
// result, so compaction cannot create orphaned tool-call messages.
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
			// Keep at least one message for count-only compaction. Token compaction
			// may replace the whole prefix when a single result is oversized.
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
