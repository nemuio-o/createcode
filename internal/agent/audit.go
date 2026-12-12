package agent

import (
	"context"
	"errors"
	"strings"

	"github.com/nemuio-o/createcode/internal/provider"
)

var ErrAuditInconclusive = errors.New("completion audit: no verdict in response")

type Verdict struct {
	Done   bool
	Reason string
}

type Auditor struct {
	client Completer
	model  string
}

func NewAuditor(client Completer, model string) *Auditor {
	return &Auditor{client: client, model: model}
}

func (a *Auditor) Audit(ctx context.Context, goal, condition, work string) (Verdict, error) {
	if err := ctx.Err(); err != nil {
		return Verdict{}, err
	}
	if a == nil || a.client == nil {
		return Verdict{}, errors.New("completion audit: no auditor configured")
	}
	goal = strings.TrimSpace(goal)
	condition = strings.TrimSpace(condition)
	work = strings.TrimSpace(work)
	if goal == "" && condition == "" {
		return Verdict{}, errors.New("completion audit: nothing to audit (no goal or completion condition)")
	}

	var b strings.Builder
	b.WriteString("You are an independent completion auditor. Do not trust the worker's claim; judge from the evidence given.\n")
	if goal != "" {
		b.WriteString("Goal: " + goal + "\n")
	}
	if condition != "" {
		b.WriteString("Completion condition: " + condition + "\n")
	}
	b.WriteString("Worker's final report:\n" + work + "\n\n")
	b.WriteString("Decide whether the goal and completion condition are actually satisfied. ")
	b.WriteString("Start your reply with exactly one line: \"VERDICT: DONE\" or \"VERDICT: NOT_DONE\". ")
	b.WriteString("Then give a short reason on the following lines.")

	resp, err := a.client.Chat(ctx, a.model, []provider.Message{{Role: provider.RoleUser, Content: b.String()}}, nil)
	if err != nil {
		return Verdict{}, err
	}
	if resp == nil || len(resp.Choices) == 0 {
		return Verdict{}, ErrAuditInconclusive
	}
	v, ok := parseVerdict(resp.Choices[0].Message.Content)
	if !ok {
		return Verdict{}, ErrAuditInconclusive
	}
	return v, nil
}

func parseVerdict(s string) (Verdict, bool) {
	up := strings.ToUpper(s)
	i := strings.Index(up, "VERDICT:")
	if i < 0 {
		return Verdict{}, false
	}

	rest := strings.TrimLeft(s[i+len("VERDICT:"):], " \t")
	u := strings.ReplaceAll(strings.ToUpper(rest), "_", " ")

	var (
		done bool
		n    int
	)
	switch {
	case hasVerdictToken(u, "NOT DONE"):
		done, n = false, len("NOT DONE")
	case hasVerdictToken(u, "DONE"):
		done, n = true, len("DONE")
	default:
		return Verdict{}, false
	}
	return Verdict{Done: done, Reason: strings.TrimSpace(rest[n:])}, true
}

func hasVerdictToken(u, tok string) bool {
	if !strings.HasPrefix(u, tok) {
		return false
	}
	if len(u) == len(tok) {
		return true
	}
	c := u[len(tok)]
	return !(c >= 'A' && c <= 'Z')
}
