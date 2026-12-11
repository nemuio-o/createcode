package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/nemuio-o/createcode/internal/approval"
	"github.com/nemuio-o/createcode/internal/cliui"
	"github.com/nemuio-o/createcode/internal/tool"
)

// terminalAsker selects the interactive question UI. A fully interactive
// terminal gets the picker-based asker; everything else keeps the line prompts.
func terminalAsker(out *os.File) tool.Asker {
	if out != nil && cliui.IsTTY(os.Stdin) && cliui.IsTTY(os.Stdout) && cliui.IsTTY(out) {
		return newTUIAsker(cliui.New(os.Stdin, out, os.Stderr))
	}
	return &tool.CLIAsker{In: os.Stdin, Out: out}
}

// turnIndicator stops whatever progress indicator the running turn shows, so a
// question rendered mid-turn is not overdrawn by spinner frames.
var (
	turnIndicatorMu sync.Mutex
	turnIndicator   func()
)

// setTurnIndicator registers stop for the running turn and returns a func that
// unregisters it.
func setTurnIndicator(stop func()) func() {
	turnIndicatorMu.Lock()
	turnIndicator = stop
	turnIndicatorMu.Unlock()
	return func() {
		turnIndicatorMu.Lock()
		turnIndicator = nil
		turnIndicatorMu.Unlock()
	}
}

func pauseTurnIndicator() {
	turnIndicatorMu.Lock()
	stop := turnIndicator
	turnIndicatorMu.Unlock()
	if stop != nil {
		stop()
	}
}

// indicatorPausingApprover stops the turn indicator before an interactive
// approval prompt is drawn, so the prompt starts on its own line.
type indicatorPausingApprover struct {
	next approval.Approver
}

func (a indicatorPausingApprover) Approve(ctx context.Context, toolName string, args json.RawMessage) (bool, error) {
	pauseTurnIndicator()
	return a.next.Approve(ctx, toolName, args)
}

func (a indicatorPausingApprover) ApproveWithReason(ctx context.Context, toolName string, args json.RawMessage, reason string) (bool, error) {
	pauseTurnIndicator()
	if reasoned, ok := a.next.(approval.ReasonedApprover); ok {
		return reasoned.ApproveWithReason(ctx, toolName, args, reason)
	}
	return a.next.Approve(ctx, toolName, args)
}

// tuiAsker renders ask_user questions with the same pickers as the chat UI.
type tuiAsker struct {
	term   *cliui.Terminal
	reader *bufio.Reader
}

func newTUIAsker(term *cliui.Terminal) *tuiAsker {
	return &tuiAsker{term: term}
}

func (a *tuiAsker) Ask(ctx context.Context, _ string, questions []tool.Question) ([][]string, error) {
	pauseTurnIndicator()
	answers := make([][]string, 0, len(questions))
	for i, question := range questions {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		labels, err := a.askOne(question, i+1, len(questions))
		if err != nil {
			return nil, err
		}
		answers = append(answers, labels)
	}
	return answers, nil
}

func (a *tuiAsker) askOne(q tool.Question, index, total int) ([]string, error) {
	theme := a.term.Theme()
	fmt.Fprintf(a.term.Out, "\n%s %s\n", theme.Dim(fmt.Sprintf("[%d/%d]", index, total)), theme.Bold(q.Question))
	if q.Header != "" {
		fmt.Fprintf(a.term.Out, "  %s\n", theme.Dim(q.Header))
	}
	if len(q.Options) == 0 {
		return a.readAnswer()
	}
	items := make([]cliui.Item, 0, len(q.Options)+1)
	for _, opt := range q.Options {
		items = append(items, cliui.Item{Label: opt.Label, Detail: opt.Description})
	}
	if q.AllowCustom {
		items = append(items, cliui.Item{Label: "Other (type an answer)"})
	}
	if q.MultiSelect {
		var selected []int
		var err error
		if q.AllowCustom {
			selected, err = cliui.MultiSelectOptional(a.term, "Select answers", items)
		} else {
			selected, err = cliui.MultiSelect(a.term, "Select answers", items)
		}
		if err != nil {
			return nil, err
		}
		labels := make([]string, 0, len(selected))
		for _, i := range selected {
			if q.AllowCustom && i == len(q.Options) {
				continue
			}
			labels = append(labels, q.Options[i].Label)
		}
		if len(labels) == 0 && q.AllowCustom {
			return a.readAnswer()
		}
		if len(labels) == 0 {
			return nil, io.EOF
		}
		return labels, nil
	}
	pick, err := cliui.SelectItems(a.term, "Choose an answer", items)
	if err != nil {
		return nil, err
	}
	if pick < 0 {
		return nil, io.EOF
	}
	if q.AllowCustom && pick == len(q.Options) {
		return a.readAnswer()
	}
	return []string{q.Options[pick].Label}, nil
}

func (a *tuiAsker) readAnswer() ([]string, error) {
	if a.reader == nil {
		a.reader = bufio.NewReader(a.term.In)
	}
	for {
		fmt.Fprint(a.term.Out, a.term.Theme().Dim("answer › "))
		line, err := a.reader.ReadString('\n')
		if err != nil && strings.TrimSpace(line) == "" {
			return nil, io.EOF
		}
		if answer := strings.TrimSpace(line); answer != "" {
			return []string{answer}, nil
		}
	}
}
