package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/cliui"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/rewind"
	"github.com/nemuio-o/createcode/internal/session"
)

// maxChatTimeout matches the server's largest per-run wall-clock limit.
const maxChatTimeout = 24 * time.Hour

// rewindArgs is the parsed form of "/rewind [code|conversation|both] [seq]".
type rewindArgs struct {
	Mode    string
	HasMode bool
	Seq     int
	HasSeq  bool
}

func rewindMode(tok string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(tok)) {
	case "code":
		return rewind.ModeCode, true
	case "conversation":
		return rewind.ModeConversation, true
	case "both":
		return rewind.ModeBoth, true
	}
	return "", false
}

func parseRewindArgs(tokens []string) (rewindArgs, error) {
	out := rewindArgs{Mode: rewind.ModeBoth}
	if len(tokens) > 2 {
		return out, errors.New("usage: /rewind [code|conversation|both] [seq]")
	}
	for _, token := range tokens {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}
		if mode, ok := rewindMode(token); ok {
			if out.HasMode {
				return out, errors.New("usage: /rewind [code|conversation|both] [seq]")
			}
			out.Mode, out.HasMode = mode, true
			continue
		}
		n, err := strconv.Atoi(token)
		if err != nil || n < 0 {
			return out, fmt.Errorf("invalid rewind argument %q (use a mode and a message seq)", token)
		}
		if out.HasSeq {
			return out, errors.New("usage: /rewind [code|conversation|both] [seq]")
		}
		out.Seq, out.HasSeq = n, true
	}
	return out, nil
}

// parseForkArgs parses "/fork [seq]". A nil result copies the whole session.
func parseForkArgs(tokens []string) (*int, error) {
	if len(tokens) == 0 {
		return nil, nil
	}
	if len(tokens) > 1 {
		return nil, errors.New("usage: /fork [seq]")
	}
	n, err := strconv.Atoi(strings.TrimSpace(tokens[0]))
	if err != nil || n < 0 {
		return nil, fmt.Errorf("invalid fork seq %q", tokens[0])
	}
	return &n, nil
}

// parseTimeout parses "/timeout [duration|off]". A zero duration with set=true
// disables the limit.
func parseTimeout(raw string) (time.Duration, bool, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return 0, false, nil
	}
	if trimmed == "off" || trimmed == "0" {
		return 0, true, nil
	}
	d, err := time.ParseDuration(trimmed)
	if err != nil {
		return 0, true, fmt.Errorf("invalid duration %q (use 90s, 10m, 2h or off)", raw)
	}
	if d <= 0 {
		return 0, true, nil
	}
	if d > maxChatTimeout {
		return 0, true, fmt.Errorf("timeout must be at most 24h")
	}
	return d, true, nil
}

// chatTimeoutFromEnv mirrors the server's CREATECODE_RUN_TIMEOUT parsing.
func chatTimeoutFromEnv() time.Duration {
	raw := strings.TrimSpace(os.Getenv("CREATECODE_RUN_TIMEOUT"))
	if raw == "" || raw == "0" {
		return 0
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0
	}
	if d > maxChatTimeout {
		return maxChatTimeout
	}
	return d
}

// retryTarget finds the last user prompt when no assistant reply was stored
// after it, i.e. the turn failed, timed out or was interrupted.
func retryTarget(messages []session.StoredMessage) (seq int, prompt string, ok bool) {
	lastUser := -1
	for i, message := range messages {
		if message.Message.Role == provider.RoleUser {
			lastUser = i
		}
	}
	if lastUser < 0 {
		return 0, "", false
	}
	for _, message := range messages[lastUser+1:] {
		if message.Message.Role == provider.RoleAssistant {
			return 0, "", false
		}
	}
	return messages[lastUser].Seq, messages[lastUser].Message.Content, true
}

func firstLine(text string, max int) string {
	line := strings.TrimSpace(text)
	if idx := strings.IndexByte(line, '\n'); idx >= 0 {
		line = strings.TrimSpace(line[:idx])
	}
	if line == "" {
		line = "(empty)"
	}
	return truncateRunes(line, max)
}

func timeoutLabel(d time.Duration) string {
	if d <= 0 {
		return "off"
	}
	return d.String()
}

func rewindSummary(res rewind.Result) string {
	return fmt.Sprintf("%d messages removed · %d files restored · %d files deleted",
		res.RemovedMessages, res.FilesRestored, res.FilesDeleted)
}

func (c *chatUI) rewindSession(raw string) error {
	if c.busy {
		return errors.New("finish the running turn first")
	}
	args, err := parseRewindArgs(strings.Fields(raw))
	if err != nil {
		return err
	}
	if c.plain {
		if !args.HasSeq || !args.HasMode {
			return errors.New("usage: /rewind <code|conversation|both> <seq>")
		}
		return c.applyRewind(args.Mode, args.Seq, false)
	}
	seq := args.Seq
	if !args.HasSeq {
		seq, err = c.pickRewindSeq()
		if err != nil || seq < 0 {
			return err
		}
	}
	mode := args.Mode
	if !args.HasMode {
		mode, err = c.pickRewindMode()
		if err != nil || mode == "" {
			return err
		}
	}
	return c.applyRewind(mode, seq, true)
}

func (c *chatUI) pickRewindSeq() (int, error) {
	stored, err := c.st.Messages(c.ctx, c.sessionID)
	if err != nil {
		return -1, err
	}
	exp, err := c.st.Export(c.ctx, c.sessionID)
	if err != nil {
		return -1, err
	}
	items := make([]cliui.Item, 0, len(stored))
	seqs := make([]int, 0, len(stored))
	for i := len(stored) - 1; i >= 0; i-- {
		if stored[i].Message.Role != provider.RoleUser {
			continue
		}
		detail := ""
		if i < len(exp.MessageCreatedAt) {
			detail = relativeTime(exp.MessageCreatedAt[i])
		}
		items = append(items, cliui.Item{
			Label:  fmt.Sprintf("#%d  %s", stored[i].Seq, firstLine(stored[i].Message.Content, 60)),
			Detail: detail,
		})
		seqs = append(seqs, stored[i].Seq)
	}
	if len(items) == 0 {
		fmt.Fprintln(c.term.Out, c.term.Theme().Dim("no user messages to rewind to"))
		return -1, nil
	}
	idx, err := cliui.SelectItems(c.term, "Rewind to message", items)
	if err != nil || idx < 0 || idx >= len(seqs) {
		return -1, err
	}
	return seqs[idx], nil
}

func (c *chatUI) pickRewindMode() (string, error) {
	items := []cliui.Item{
		{Label: "Code and conversation", Detail: rewind.ModeBoth},
		{Label: "Conversation only", Detail: rewind.ModeConversation},
		{Label: "Code only", Detail: rewind.ModeCode},
	}
	idx, err := cliui.SelectItems(c.term, "Rewind scope", items)
	if err != nil || idx < 0 || idx >= len(items) {
		return "", err
	}
	return items[idx].Detail, nil
}

func (c *chatUI) applyRewind(mode string, seq int, confirm bool) error {
	cp, err := checkpointStore(c.st)
	if err != nil {
		return err
	}
	theme := c.term.Theme()
	opts := rewind.Options{SessionID: c.sessionID, MessageSeq: seq, Root: c.ws.Root, Mode: mode, DryRun: true}
	if confirm {
		dry, err := rewind.Run(c.ctx, c.st, cp, opts)
		if err != nil {
			return err
		}
		if mode == rewind.ModeCode {
			dry.RemovedMessages = 0
		}
		fmt.Fprintf(c.term.Out, "  %s\n", rewindSummary(dry))
		choice, err := cliui.SelectItems(c.term, "Rewind", []cliui.Item{{Label: "Rewind"}, {Label: "Cancel"}})
		if err != nil {
			return err
		}
		if choice != 0 {
			return nil
		}
	}
	opts.DryRun = false
	res, err := rewind.Run(c.ctx, c.st, cp, opts)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.term.Out, "%s %s\n", theme.Green("rewound →"), rewindSummary(res))
	if mode != rewind.ModeCode {
		if err := c.reloadHistory(); err != nil {
			return err
		}
	}
	return nil
}

func (c *chatUI) reloadHistory() error {
	history, err := c.st.History(c.ctx, c.sessionID)
	if err != nil {
		return err
	}
	c.history = history
	c.ag.SetHistory(history)
	c.firstTurn = len(history) == 0
	return nil
}

func (c *chatUI) forkSession(raw string) error {
	if c.busy {
		return errors.New("finish the running turn first")
	}
	seq, err := parseForkArgs(strings.Fields(raw))
	if err != nil {
		return err
	}
	id, err := c.st.Fork(c.ctx, c.sessionID, seq)
	if err != nil {
		return err
	}
	sess, err := c.loadSession(id)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.term.Out, "%s %s  %s\n",
		c.term.Theme().Green("forked →"), shortID(id), truncateRunes(sess.Title, 40))
	return nil
}

func (c *chatUI) printTree() error {
	theme := c.term.Theme()
	const width = 56
	theme.Section(c.term.Out, "History", width)

	parent, children, err := c.st.ForkLineage(c.ctx, c.sessionID)
	if err != nil {
		return err
	}
	if parent != nil {
		link := "whole conversation"
		if parent.Seq >= 0 {
			link = fmt.Sprintf("forked at #%d", parent.Seq)
		}
		fmt.Fprintf(c.term.Out, "  %s %s  %s  %s\n",
			theme.Dim("parent"), shortID(parent.SessionID), truncateRunes(parent.Title, 40), theme.Gray(link))
	} else {
		fmt.Fprintf(c.term.Out, "  %s %s\n", theme.Dim("parent"), theme.Dim("none"))
	}
	current, err := c.st.GetSession(c.ctx, c.sessionID)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.term.Out, "  %s %s %s  %s\n",
		theme.Green("*"), shortID(c.sessionID), truncateRunes(current.Title, 40), theme.Gray("current"))
	for _, child := range children {
		link := "whole conversation"
		if child.Seq >= 0 {
			link = fmt.Sprintf("forked at #%d", child.Seq)
		}
		fmt.Fprintf(c.term.Out, "  %s %s  %s  %s\n",
			theme.Dim("-"), shortID(child.SessionID), truncateRunes(child.Title, 40), theme.Gray(link))
	}

	theme.Section(c.term.Out, "Turns", width)
	stored, err := c.st.Messages(c.ctx, c.sessionID)
	if err != nil {
		return err
	}
	exp, err := c.st.Export(c.ctx, c.sessionID)
	if err != nil {
		return err
	}
	type turn struct {
		seq       int
		content   string
		createdAt int64
	}
	turns := make([]turn, 0, len(stored))
	for i, message := range stored {
		if message.Message.Role != provider.RoleUser {
			continue
		}
		createdAt := int64(0)
		if i < len(exp.MessageCreatedAt) {
			createdAt = exp.MessageCreatedAt[i]
		}
		turns = append(turns, turn{seq: message.Seq, content: message.Message.Content, createdAt: createdAt})
	}
	if len(turns) == 0 {
		fmt.Fprintln(c.term.Out, theme.Dim("no user turns"))
		return nil
	}
	const maxTurns = 30
	if len(turns) > maxTurns {
		fmt.Fprintf(c.term.Out, "  %s\n", theme.Dim(fmt.Sprintf("… %d earlier", len(turns)-maxTurns)))
		turns = turns[len(turns)-maxTurns:]
	}
	checkpoints, err := checkpointStore(c.st)
	if err != nil {
		return err
	}
	for i, t := range turns {
		to := int64(1 << 62)
		if i+1 < len(turns) && turns[i+1].createdAt > 0 {
			to = turns[i+1].createdAt - 1
		}
		marker := ""
		if t.createdAt > 0 {
			touched, err := checkpoints.Touched(c.ctx, c.sessionID, t.createdAt, to)
			if err != nil {
				return err
			}
			if touched {
				marker = " " + theme.Cyan("●")
			}
		}
		fmt.Fprintf(c.term.Out, "  %s  %s%s\n",
			theme.Dim(fmt.Sprintf("#%-3d", t.seq)), firstLine(t.content, 60), marker)
	}
	return nil
}

func (c *chatUI) retryLast() error {
	if c.busy {
		return errors.New("finish the running turn first")
	}
	// The usual case: a turn in this chat failed, timed out or was
	// interrupted. Nothing of it was stored, so send the same prompt again.
	if c.retryPrompt != "" {
		prompt, first := c.retryPrompt, c.retryFirst
		c.retryPrompt = ""
		c.firstTurn = first
		return c.send(prompt)
	}
	// A resumed session can end with a stored prompt that never got a reply
	// (the process stopped mid-turn): drop it and send it again.
	stored, err := c.st.Messages(c.ctx, c.sessionID)
	if err != nil {
		return err
	}
	seq, prompt, ok := retryTarget(stored)
	if !ok {
		fmt.Fprintln(c.term.Out, c.term.Theme().Dim("nothing to retry"))
		return nil
	}
	cp, err := checkpointStore(c.st)
	if err != nil {
		return err
	}
	if seq > 0 {
		if _, err := rewind.Run(c.ctx, c.st, cp, rewind.Options{
			SessionID:  c.sessionID,
			MessageSeq: seq - 1,
			Root:       c.ws.Root,
			Mode:       rewind.ModeConversation,
		}); err != nil {
			return err
		}
	} else {
		plan := session.RewindPlan{SessionID: c.sessionID, MessageSeq: -1, RemovedMessages: len(stored)}
		if _, err := c.st.ApplyRewind(c.ctx, plan); err != nil {
			return err
		}
		if _, err := cp.DeleteAfter(c.ctx, c.sessionID, 0); err != nil {
			return err
		}
	}
	if err := c.reloadHistory(); err != nil {
		return err
	}
	// The stored prompt already carries the objective wrapper of a first turn.
	c.firstTurn = false
	return c.send(prompt)
}

func (c *chatUI) setTimeout(raw string) error {
	d, set, err := parseTimeout(raw)
	if err != nil {
		return err
	}
	if !set {
		fmt.Fprintf(c.term.Out, "%s %s\n", c.term.Theme().Dim("turn timeout"), timeoutLabel(c.timeout))
		return nil
	}
	c.timeout = d
	fmt.Fprintf(c.term.Out, "%s %s\n", c.term.Theme().Green("timeout →"), timeoutLabel(c.timeout))
	return nil
}
