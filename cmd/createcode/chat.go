package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/cliui"
	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/model"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/session"
	"github.com/nemuio-o/createcode/internal/tool"
)

var errExitChat = errors.New("exit chat")

// agentBuilder rebuilds the agent for a session after a model or mode change.
type agentBuilder func(model, mode, sessionID string, history []provider.Message) (*agent.Agent, error)

type chatUI struct {
	ctx        context.Context
	st         *session.Store
	ws         *tool.Workspace
	cfg        config.Config
	term       *cliui.Terminal
	out        io.Writer
	sessionID  string
	mode       string
	model      string
	goal       string
	imageParts []provider.ContentPart
	firstTurn  bool
	brief      bool
	plain      bool
	noStream   bool
	busy       bool
	timeout    time.Duration
	// retryPrompt is the last prompt whose turn failed, timed out or was
	// interrupted; retryFirst says whether it was the session's first turn.
	retryPrompt string
	retryFirst  bool
	build       agentBuilder
	ag          *agent.Agent
	history     []provider.Message
}

// newChatTerminal builds the terminal used by the interactive chat. The TUI is
// rendered on stdout so ANSI/VT applies to the same stream as the replies;
// piped runs keep the old behavior and use stderr for prompts.
func newChatTerminal() *cliui.Terminal {
	out := os.Stderr
	if cliui.IsTTY(os.Stdout) {
		out = os.Stdout
	}
	return cliui.New(os.Stdin, out, os.Stderr)
}

// chatPromptWriter chooses where approvals and questions are rendered.
func chatPromptWriter() *os.File {
	if cliui.IsTTY(os.Stdout) {
		return os.Stdout
	}
	return os.Stderr
}

// runChatUI is the interactive chat loop used by `createcode chat` and
// `createcode start --cli`.
func runChatUI(c chatUI) error {
	c.plain = !c.term.Interactive()
	if c.plain {
		return c.runPlain()
	}
	return c.runInteractive()
}

func (c *chatUI) runInteractive() error {
	defer c.term.Close()
	c.printBanner()
	hist := cliui.LoadHistory()
	defer func() { _ = hist.Save() }()
	editor := cliui.NewEditor(c.term, hist, slashNames())
	var lastInterrupt time.Time
	for {
		line, action, err := editor.ReadLine(c.prompt())
		if err != nil {
			return err
		}
		switch action {
		case cliui.ActionEOF:
			fmt.Fprintln(c.term.Out)
			return nil
		case cliui.ActionInterrupt:
			if time.Since(lastInterrupt) < 2*time.Second {
				return nil
			}
			lastInterrupt = time.Now()
			c.term.Theme().Status(c.term.Out, "press Ctrl+C again to exit")
			continue
		case cliui.ActionModeCycle:
			lastInterrupt = time.Time{}
			if err := c.cycleMode(); err != nil {
				c.printError(err)
			}
			continue
		case cliui.ActionModelPicker:
			lastInterrupt = time.Time{}
			if err := c.pickModel(); err != nil {
				c.printError(err)
			}
			continue
		case cliui.ActionSessionPicker:
			lastInterrupt = time.Time{}
			if err := c.pickSession(); err != nil {
				c.printError(err)
			}
			continue
		}
		lastInterrupt = time.Time{}
		if strings.TrimSpace(line) == "" {
			continue
		}
		if err := c.handleLine(line); err != nil {
			if errors.Is(err, errExitChat) {
				return nil
			}
			c.printError(err)
		}
	}
}

func (c *chatUI) runPlain() error {
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for {
		fmt.Fprint(c.term.Out, "> ")
		if !sc.Scan() {
			fmt.Fprintln(c.term.Out)
			return nil
		}
		line := sc.Text()
		if strings.TrimSpace(line) == "" {
			continue
		}
		if err := c.handleLine(line); err != nil {
			if errors.Is(err, errExitChat) {
				return nil
			}
			c.printError(err)
		}
	}
}

func (c *chatUI) printBanner() {
	theme := c.term.Theme()
	if c.brief {
		fmt.Fprintf(c.term.Out, "  %s  %s %s\n", theme.Badge(c.mode), theme.Gray("session"), theme.Gray(shortID(c.sessionID)))
		theme.Statusline(c.term.Out,
			"Enter send", "Ctrl+J newline", "Shift+Tab mode", "Alt+P model", "Ctrl+S sessions", "/help")
		fmt.Fprintln(c.term.Out)
		return
	}
	width := c.term.Width() - 4
	theme.Banner(c.term.Out, buildVersion, c.displayModel(), c.mode, compactHome(c.ws.Root), gitBranch(c.ws.Root), shortID(c.sessionID), len(model.All()), width)
	theme.Statusline(c.term.Out,
		"Enter send", "Ctrl+J newline", "Shift+Tab mode", "Alt+P model", "Ctrl+S sessions", "/help")
	theme.Tip(c.term.Out, "Tip: /model switches immediately · /mode changes the tool policy")
	fmt.Fprintln(c.term.Out)
}

func (c *chatUI) prompt() string {
	theme := c.term.Theme()
	return theme.Cyan("▌") + " " + theme.Badge(c.mode) + " " + theme.Gray(shortModel(c.model)) + " " + theme.Dim("›") + " "
}

func (c *chatUI) printError(err error) {
	fmt.Fprintln(c.term.Out, c.term.Theme().Red("error: "+err.Error()))
}

func (c *chatUI) handleLine(line string) error {
	line = strings.TrimSpace(line)
	switch line {
	case ":q", ":quit", ":exit":
		return errExitChat
	case ":session":
		fmt.Fprintln(c.term.Out, c.sessionID)
		return nil
	case ":new":
		return c.newSession()
	}
	if strings.HasPrefix(line, "/") {
		return c.handleSlash(line)
	}
	return c.send(line)
}

func (c *chatUI) send(text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if c.busy {
		return errors.New("a turn is already running")
	}
	// A failed turn is not persisted, so /retry needs the prompt as typed.
	original, wasFirst := text, c.firstTurn
	sendImages := c.firstTurn && len(c.imageParts) > 0
	if c.firstTurn {
		text = objectivePrompt(c.goal, text)
		c.firstTurn = false
	}
	turnCtx := c.ctx
	if c.timeout > 0 {
		var cancel context.CancelFunc
		turnCtx, cancel = context.WithTimeout(c.ctx, c.timeout)
		defer cancel()
	}
	spinner := cliui.StartSpinner(c.term.Out, "thinking · "+shortModel(c.model), c.term.Interactive(), c.term.Theme())
	var stream *streamWriter
	if !c.plain && streamingEnabled(c.noStream) {
		stream = newStreamWriter(c.out)
		interrupted := false
		c.ag.SetStreamHandler(func(delta string) {
			if !interrupted {
				interrupted = true
				spinner.Stop()
			}
			stream.Write(delta)
		})
		defer c.ag.SetStreamHandler(nil)
	}
	// A question, picker or approval prompt shown during the turn must not be
	// overdrawn by the spinner or glued onto a streamed line.
	clearIndicator := setTurnIndicator(func() {
		spinner.Stop()
		if stream != nil {
			stream.finish()
		}
	})
	defer clearIndicator()
	c.busy = true
	defer func() { c.busy = false }()
	applyPromptStrategy(c.ag, text, c.cfg.BudgetSteps)
	started := time.Now()
	var reply string
	var err error
	if sendImages {
		parts := make([]provider.ContentPart, 0, len(c.imageParts)+1)
		parts = append(parts, provider.TextPart(text))
		parts = append(parts, c.imageParts...)
		reply, err = c.ag.RunMessage(turnCtx, provider.Message{Role: provider.RoleUser, Content: text, Parts: parts})
	} else {
		reply, err = c.ag.Run(turnCtx, text)
	}
	spinner.Stop()
	if c.ag.UsageUnknown() {
		_ = c.st.AddUsageUnknown(c.ctx, c.sessionID)
	}
	in, out := c.ag.Usage()
	if in+out > 0 {
		_ = c.st.AddUsage(c.ctx, c.sessionID, in, out)
	}
	if err != nil {
		if stream != nil {
			stream.finish()
		}
		c.retryPrompt, c.retryFirst = original, wasFirst
		// Drop the partial in-memory turn so the session continues from
		// exactly what was persisted (nothing of a failed turn is stored).
		if reloadErr := c.reloadHistory(); reloadErr != nil {
			return errors.Join(err, reloadErr)
		}
		c.firstTurn = wasFirst
		if c.timeout > 0 && (errors.Is(err, context.DeadlineExceeded) || errors.Is(turnCtx.Err(), context.DeadlineExceeded)) {
			fmt.Fprintln(c.term.Out, c.term.Theme().Red(fmt.Sprintf("timed out after %s · /retry runs it again", c.timeout)))
			return nil
		}
		return fmt.Errorf("%w · /retry runs it again", err)
	}
	c.retryPrompt = ""
	if err := c.st.AppendMessages(c.ctx, c.sessionID, c.ag.NewMessages()); err != nil {
		return err
	}
	c.history = c.ag.History()
	if stream != nil && stream.Wrote() {
		stream.finish()
	} else if strings.TrimSpace(reply) != "" {
		c.term.Theme().Reply(c.out, reply)
	}
	elapsed := time.Since(started)
	c.term.Theme().Status(c.term.Out, fmt.Sprintf(
		"%s  %s  %s in / %s out  %s  %s",
		shortModel(c.model),
		formatDuration(elapsed),
		humanTokens(in), humanTokens(out),
		c.mode, shortID(c.sessionID)))
	fmt.Fprintln(c.term.Out)
	return nil
}

func (c *chatUI) handleSlash(line string) error {
	body := strings.TrimPrefix(strings.TrimSpace(line), "/")
	name, arg := body, ""
	if idx := strings.IndexAny(body, " \t"); idx >= 0 {
		name = body[:idx]
		arg = strings.TrimSpace(body[idx+1:])
	}
	switch strings.ToLower(name) {
	case "help", "h", "?":
		c.printHelp()
	case "model":
		if arg == "" {
			if c.plain {
				c.printModels()
				return nil
			}
			return c.pickModel()
		}
		return c.setModel(arg)
	case "mode":
		if arg == "" {
			c.printModes()
			return nil
		}
		if arg == "cycle" || arg == "next" {
			return c.cycleMode()
		}
		return c.setMode(arg)
	case "sessions", "resume":
		if arg == "" {
			if c.plain {
				c.printSessions()
				return nil
			}
			return c.pickSession()
		}
		return c.resumeSession(arg)
	case "new", "clear":
		return c.newSession()
	case "rename":
		if arg == "" {
			return errors.New("usage: /rename <title>")
		}
		if err := c.st.SetTitle(c.ctx, c.sessionID, arg); err != nil {
			return err
		}
		fmt.Fprintf(c.term.Out, "%s %s\n", c.term.Theme().Green("renamed →"), arg)
	case "status":
		c.printStatus()
	case "export":
		return c.exportSession(arg)
	case "compact":
		return c.compact()
	case "update":
		if arg == "install" || arg == "now" {
			return updateCmd([]string{"--yes"})
		}
		return updateCmd([]string{"--check"})
	case "hotkeys", "keys":
		c.printHotkeys()
	case "rewind":
		return c.rewindSession(arg)
	case "fork":
		return c.forkSession(arg)
	case "tree":
		return c.printTree()
	case "retry":
		return c.retryLast()
	case "timeout":
		return c.setTimeout(arg)
	case "exit", "quit", "q":
		return errExitChat
	default:
		return fmt.Errorf("unknown command /%s (try /help)", name)
	}
	return nil
}

func (c *chatUI) printHelp() {
	theme := c.term.Theme()
	const width = 56
	theme.Section(c.term.Out, "Session", width)
	c.printRows([][2]string{
		{"/sessions [id]", "resume a session (Ctrl+S)"},
		{"/new · /clear", "start a new session"},
		{"/rename <title>", "rename the current session"},
		{"/export [file]", "write the session JSON"},
		{"/status", "model, mode, cwd and tokens"},
	}, 28)
	theme.Section(c.term.Out, "Model & mode", width)
	c.printRows([][2]string{
		{"/model [name|id]", "switch model (Alt+P opens the picker)"},
		{"/mode [name]", "build | plan | ask | architect"},
		{"/compact", "compact the conversation now"},
		{"/update [install]", "check for or install a release"},
	}, 28)
	theme.Section(c.term.Out, "History", width)
	c.printRows([][2]string{
		{"/rewind [mode] [seq]", "restore a message (picker in the TTY)"},
		{"/fork [seq]", "branch this session"},
		{"/tree", "show forks and user turns"},
		{"/retry", "re-send the last unfinished prompt"},
		{"/timeout [duration]", "per-turn limit (off disables)"},
	}, 28)
	theme.Section(c.term.Out, "View", width)
	c.printRows([][2]string{
		{"/help", "show this help"},
		{"/hotkeys", "show keys"},
	}, 28)
	theme.Section(c.term.Out, "Exit", width)
	c.printRows([][2]string{
		{"/exit · /quit", "exit"},
	}, 28)
	fmt.Fprintln(c.term.Out)
	c.printHotkeys()
}

func (c *chatUI) printRows(rows [][2]string, pad int) {
	theme := c.term.Theme()
	for _, row := range rows {
		fmt.Fprintf(c.term.Out, "  %s %s\n", theme.Cyan(fmt.Sprintf("%-*s", pad, row[0])), row[1])
	}
}

func (c *chatUI) printHotkeys() {
	theme := c.term.Theme()
	const width = 56
	theme.Section(c.term.Out, "Keys", width)
	c.printRows([][2]string{
		{"Enter", "send"},
		{"Ctrl+J", "newline"},
		{"↑ / ↓", "history"},
		{"Tab", "complete slash command"},
		{"Shift+Tab", "cycle mode"},
		{"Alt+P", "model picker"},
		{"Ctrl+S", "session picker"},
		{"Esc", "clear input"},
		{"Ctrl+C ×2", "exit"},
		{"Ctrl+D", "exit"},
	}, 14)
}

func (c *chatUI) printModes() {
	theme := c.term.Theme()
	fmt.Fprintf(c.term.Out, "  %s %s\n", theme.Dim("mode"), theme.Badge(c.mode))
	const width = 56
	theme.Section(c.term.Out, "Modes", width)
	c.printRows([][2]string{
		{"build", "edit and run tools (approval applies)"},
		{"plan", "read-only; may write Markdown plans"},
		{"ask", "answer only; no edits"},
		{"architect", "design and trade-offs; read-only"},
	}, 12)
	fmt.Fprintln(c.term.Out, theme.Dim("  use /mode <name> or Shift+Tab"))
}

func (c *chatUI) printModels() {
	for _, m := range model.All() {
		marker := " "
		if m.ID == c.model {
			marker = "*"
		}
		fmt.Fprintf(c.term.Out, "%s %-34s %s · %s\n", marker, m.ID, m.Name, m.Group)
	}
}

func (c *chatUI) printSessions() {
	page, err := c.st.ListSessionsPage(c.ctx, 30, 0)
	if err != nil {
		c.printError(err)
		return
	}
	if len(page) == 0 {
		fmt.Fprintln(c.term.Out, c.term.Theme().Dim("no sessions"))
		return
	}
	for _, s := range page {
		marker := " "
		if s.ID == c.sessionID {
			marker = "*"
		}
		fmt.Fprintf(c.term.Out, "%s %s  %s  %s\n", marker, shortID(s.ID), truncateRunes(s.Title, 48), relativeTime(s.UpdatedAt))
	}
	fmt.Fprintln(c.term.Out, c.term.Theme().Dim("use /resume <id>"))
}

func (c *chatUI) pickModel() error {
	all := append([]model.Model(nil), model.All()...)
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Group != all[j].Group {
			return all[i].Group < all[j].Group
		}
		return all[i].Name < all[j].Name
	})
	items := make([]cliui.Item, 0, len(all)+8)
	ids := make([]string, 0, len(all)+8)
	found := false
	for _, m := range all {
		if m.ID == c.model {
			found = true
			break
		}
	}
	if !found {
		items = append(items, cliui.Item{Label: c.model, Detail: "current (not in catalog)", Current: true})
		ids = append(ids, c.model)
	}
	group := ""
	for _, m := range all {
		if m.Group != group {
			group = m.Group
			items = append(items, cliui.Item{Header: true, Label: group})
			ids = append(ids, "")
		}
		detail := m.ID
		if m.Free {
			detail += " · free"
		}
		if m.Vision {
			detail += " · vision"
		}
		items = append(items, cliui.Item{Label: m.Name, Detail: detail, Current: m.ID == c.model})
		ids = append(ids, m.ID)
	}
	idx, err := cliui.SelectItems(c.term, "Switch model", items)
	if err != nil {
		return err
	}
	if idx < 0 || idx >= len(ids) || ids[idx] == "" {
		return nil
	}
	return c.setModel(ids[idx])
}

func (c *chatUI) setModel(raw string) error {
	normalized, err := normalizeSessionModel(raw)
	if err != nil {
		return err
	}
	if err := c.st.UpdateSessionMeta(c.ctx, c.sessionID, nil, &normalized, nil, nil); err != nil {
		return err
	}
	c.ag.SetModel(normalized)
	c.model = normalized
	fmt.Fprintf(c.term.Out, "%s %s\n", c.term.Theme().Green("model →"), c.displayModel())
	return nil
}

func (c *chatUI) cycleMode() error {
	order := []string{"build", "plan", "ask", "architect"}
	next := "build"
	for i, mode := range order {
		if mode == c.mode {
			next = order[(i+1)%len(order)]
			break
		}
	}
	return c.setMode(next)
}

func (c *chatUI) setMode(raw string) error {
	normalized, err := agent.NormalizeMode(raw)
	if err != nil {
		return err
	}
	if normalized == c.mode {
		fmt.Fprintf(c.term.Out, "%s %s\n", c.term.Theme().Dim("mode"), c.term.Theme().Badge(c.mode))
		return nil
	}
	history := c.ag.History()
	next, err := c.build(c.model, normalized, c.sessionID, history)
	if err != nil {
		return err
	}
	if err := c.st.SetSessionMode(c.ctx, c.sessionID, normalized); err != nil {
		return err
	}
	c.ag = next
	c.mode = normalized
	c.history = history
	fmt.Fprintf(c.term.Out, "%s %s\n", c.term.Theme().Green("mode →"), c.term.Theme().Badge(c.mode))
	return nil
}

func (c *chatUI) newSession() error {
	id, err := c.st.CreateProjectSession(c.ctx, "(chat)", c.ws.Root, c.model)
	if err != nil {
		return err
	}
	_ = c.st.SetSessionMode(c.ctx, id, c.mode)
	next, err := c.build(c.model, c.mode, id, nil)
	if err != nil {
		return err
	}
	c.sessionID = id
	c.ag = next
	c.history = nil
	c.firstTurn = true
	fmt.Fprintf(c.term.Out, "%s %s\n", c.term.Theme().Green("new session →"), shortID(c.sessionID))
	return nil
}

func (c *chatUI) pickSession() error {
	page, err := c.st.ListSessionsPage(c.ctx, 40, 0)
	if err != nil {
		return err
	}
	if len(page) == 0 {
		fmt.Fprintln(c.term.Out, c.term.Theme().Dim("no sessions"))
		return nil
	}
	items := make([]cliui.Item, 0, len(page)+2)
	ids := make([]string, 0, len(page)+2)
	appendGroup := func(title string, sessions []session.Session) {
		if len(sessions) == 0 {
			return
		}
		items = append(items, cliui.Item{Header: true, Label: title})
		ids = append(ids, "")
		for _, s := range sessions {
			label := truncateRunes(s.Title, 42)
			if strings.TrimSpace(label) == "" {
				label = "(no title)"
			}
			detail := shortID(s.ID) + " · " + relativeTime(s.UpdatedAt)
			items = append(items, cliui.Item{Label: label, Detail: detail, Current: s.ID == c.sessionID})
			ids = append(ids, s.ID)
		}
	}
	current, other := make([]session.Session, 0, len(page)), make([]session.Session, 0, len(page))
	for _, s := range page {
		if samePath(s.CWD, c.ws.Root) {
			current = append(current, s)
		} else {
			other = append(other, s)
		}
	}
	appendGroup("This workspace", current)
	appendGroup("Other workspaces", other)
	idx, err := cliui.SelectItems(c.term, "Resume session", items)
	if err != nil {
		return err
	}
	if idx < 0 || idx >= len(ids) || ids[idx] == "" {
		return nil
	}
	return c.resumeSession(ids[idx])
}

func (c *chatUI) resumeSession(id string) error {
	sess, err := c.loadSession(id)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.term.Out, "%s %s  %s  %s\n",
		c.term.Theme().Green("resumed →"), shortID(id), truncateRunes(sess.Title, 40), relativeTime(sess.UpdatedAt))
	if sess.CWD != "" && !samePath(sess.CWD, c.ws.Root) {
		fmt.Fprintln(c.term.Out, c.term.Theme().Yellow("note: session workspace is "+sess.CWD))
	}
	return nil
}

// loadSession reads a session and its history and makes it the active chat.
func (c *chatUI) loadSession(id string) (*session.Session, error) {
	sess, err := c.st.GetSession(c.ctx, id)
	if err != nil {
		return nil, err
	}
	if sess == nil {
		return nil, fmt.Errorf("session %s not found", id)
	}
	history, err := c.st.History(c.ctx, id)
	if err != nil {
		return nil, err
	}
	modelID := sess.Model
	if strings.TrimSpace(modelID) == "" {
		modelID = c.cfg.Model
	}
	mode := sess.Mode
	if strings.TrimSpace(mode) == "" {
		mode = "build"
	}
	if normalized, err := agent.NormalizeMode(mode); err == nil {
		mode = normalized
	}
	next, err := c.build(modelID, mode, id, history)
	if err != nil {
		return nil, err
	}
	c.sessionID = id
	c.model = modelID
	c.mode = mode
	c.history = history
	c.ag = next
	c.firstTurn = len(history) == 0
	return sess, nil
}

func (c *chatUI) printStatus() {
	theme := c.term.Theme()
	theme.Statusline(c.term.Out,
		"model "+c.displayModel(),
		"mode "+c.mode,
		"cwd "+compactHome(c.ws.Root),
		gitBranch(c.ws.Root),
		"session "+shortID(c.sessionID))
	in, out := c.ag.Usage()
	theme.Status(c.term.Out, fmt.Sprintf("tokens %s in / %s out · db %s", humanTokens(in), humanTokens(out), databasePath()))
}

func (c *chatUI) exportSession(path string) error {
	exp, err := c.st.Export(c.ctx, c.sessionID)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(exp, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if path == "" {
		path = fmt.Sprintf("createcode-session-%s.json", shortID(c.sessionID))
	}
	if path == "-" {
		_, err = os.Stdout.Write(data)
		return err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(c.term.Out, "%s %s\n", c.term.Theme().Green("exported →"), path)
	return nil
}

func (c *chatUI) compact() error {
	fmt.Fprintln(c.term.Out, c.term.Theme().Dim("compacting…"))
	if err := c.ag.CompactNow(c.ctx); err != nil {
		return err
	}
	c.history = c.ag.History()
	fmt.Fprintf(c.term.Out, "%s %d messages\n", c.term.Theme().Green("compacted →"), len(c.history))
	return nil
}

func (c *chatUI) displayModel() string {
	if m, ok := model.Resolve(c.model); ok {
		return m.Name + " (" + m.ID + ")"
	}
	return c.model
}

func slashNames() []string {
	return []string{
		"/help", "/model", "/mode", "/sessions", "/resume", "/new", "/clear",
		"/rename", "/status", "/compact", "/update", "/export", "/hotkeys", "/exit", "/quit",
		"/rewind", "/fork", "/tree", "/retry", "/timeout",
	}
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

func shortModel(id string) string {
	if m, ok := model.Resolve(id); ok {
		return m.Name
	}
	return id
}

func relativeTime(ms int64) string {
	if ms <= 0 {
		return ""
	}
	t := time.UnixMilli(ms)
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	default:
		return t.Format("2006-01-02")
	}
}

func samePath(a, b string) bool {
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return strings.EqualFold(a, b)
	}
	return strings.EqualFold(filepath.Clean(aa), filepath.Clean(bb))
}

func databasePath() string {
	if path := strings.TrimSpace(os.Getenv("CREATECODE_DB")); path != "" {
		return path
	}
	if path, err := session.DefaultPath(); err == nil {
		return path
	}
	return "(default)"
}

func compactHome(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return path
	}
	if strings.EqualFold(path, home) {
		return "~"
	}
	prefix := home + string(os.PathSeparator)
	if strings.HasPrefix(strings.ToLower(path), strings.ToLower(prefix)) {
		return "~" + path[len(home):]
	}
	return path
}

func gitBranch(root string) string {
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", root, "rev-parse", "--abbrev-ref", "HEAD").Output()
	if err != nil {
		return ""
	}
	branch := strings.TrimSpace(string(out))
	if branch == "" || branch == "HEAD" {
		return ""
	}
	return branch
}

func humanTokens(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

func formatDuration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
}
