package cliui

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
)

// Theme renders ANSI styling when the output is a color terminal.
type Theme struct {
	enabled bool
}

// NewTheme builds a theme. Colors are emitted only when enabled is true.
func NewTheme(enabled bool) *Theme {
	return &Theme{enabled: enabled}
}

func (t *Theme) wrap(code, s string) string {
	if t == nil || !t.enabled || s == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (t *Theme) Bold(s string) string    { return t.wrap("1", s) }
func (t *Theme) Dim(s string) string     { return t.wrap("2", s) }
func (t *Theme) Cyan(s string) string    { return t.wrap("36", s) }
func (t *Theme) Green(s string) string   { return t.wrap("32", s) }
func (t *Theme) Yellow(s string) string  { return t.wrap("33", s) }
func (t *Theme) Red(s string) string     { return t.wrap("31", s) }
func (t *Theme) Magenta(s string) string { return t.wrap("35", s) }
func (t *Theme) Gray(s string) string    { return t.wrap("90", s) }

// Badge renders the mode badge used by the prompt and status line.
func (t *Theme) Badge(mode string) string {
	if mode == "" {
		mode = "build"
	}
	code := "42;30" // green background
	switch mode {
	case "plan":
		code = "43;30"
	case "ask", "architect":
		code = "45;30"
	}
	return t.wrap(code, " "+mode+" ")
}

// Logo prints the CREATECODE block wordmark. Narrow terminals get a compact
// wordmark instead of the three-line mark.
func (t *Theme) Logo(w io.Writer, width int) {
	if width < 44 {
		fmt.Fprintf(w, "  %s\n", t.Bold(t.Cyan("CreateCode")))
		return
	}
	lines := []string{
		"█▀▀ █▀▄ █▀▀ █▀█ ▀█▀ █▀▀ █▀▀ █▀█ █▀▄ █▀▀",
		"█   █▀▄ █▀▀ █▀█  █  █▀▀ █   █ █ █ █ █▀▀",
		"▀▀▀ ▀ ▀ ▀▀▀ ▀ ▀  ▀  ▀▀▀ ▀▀▀ ▀▀▀ ▀▀▀ ▀▀▀",
	}
	for _, line := range lines {
		fmt.Fprintf(w, "  %s\n", t.Bold(t.Cyan(line)))
	}
}

// Launcher prints the branding shown before the CLI/GUI choice.
func (t *Theme) Launcher(w io.Writer, version, models, cwd string, width int) {
	if width < 40 {
		width = 40
	}
	fmt.Fprintln(w)
	t.Logo(w, width)
	fmt.Fprintln(w)
	fmt.Fprintf(w, "  %s %s %s\n", t.Dim("#"), t.Bold(t.Cyan("CreateCode")), t.Gray(version))
	fmt.Fprintf(w, "  %s %s\n", t.Dim("#"), t.Gray("models: ")+t.Cyan(models))
	fmt.Fprintf(w, "  %s %s\n", t.Dim("#"), cwd)
	fmt.Fprintln(w)
}

// Banner prints the session header in the Command Code style: a block-art
// mark, comment-style version/model/cwd rows, then the mode/session line.
func (t *Theme) Banner(w io.Writer, version, model, mode, cwd, branch, session string, modelCount, width int) {
	if width < 40 {
		width = 40
	}
	if width > 72 {
		width = 72
	}
	fmt.Fprintln(w)
	t.Logo(w, width)
	fmt.Fprintln(w)
	fmt.Fprintf(w, "  %s %s %s\n", t.Dim("#"), t.Bold(t.Cyan("CreateCode")), t.Gray(version))
	models := model
	if modelCount > 0 {
		models += fmt.Sprintf("  ·  %d available", modelCount)
	}
	fmt.Fprintf(w, "  %s %s\n", t.Dim("#"), t.Gray("models: ")+t.Cyan(models))
	location := cwd
	if branch != "" {
		location += "  " + t.Magenta("("+branch+")")
	}
	fmt.Fprintf(w, "  %s %s\n", t.Dim("#"), location)
	fmt.Fprintf(w, "  %s  %s %s\n", t.Badge(mode), t.Gray("session"), t.Gray(session))
	t.Rule(w, width)
}

// Rule prints a dim horizontal rule.
func (t *Theme) Rule(w io.Writer, width int) {
	if width < 1 {
		width = 1
	}
	fmt.Fprintf(w, "%s\n", t.Dim(strings.Repeat("─", width)))
}

// Section prints a bold section heading with a dim rule under it.
func (t *Theme) Section(w io.Writer, title string, width int) {
	fmt.Fprintf(w, "\n%s\n", t.Bold(title))
	t.Rule(w, width)
}

// KeyValue prints an aligned key/value row.
func (t *Theme) KeyValue(w io.Writer, key, value string) {
	fmt.Fprintf(w, "  %s %s\n", t.Dim(fmt.Sprintf("%-8s", key)), value)
}

// Tip prints a dim hint line.
func (t *Theme) Tip(w io.Writer, text string) {
	fmt.Fprintf(w, "  %s\n", t.Dim(text))
}

// Statusline prints a dim, separator-joined row (model · mode · cwd · session).
func (t *Theme) Statusline(w io.Writer, parts ...string) {
	clean := make([]string, 0, len(parts))
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			clean = append(clean, p)
		}
	}
	if len(clean) == 0 {
		return
	}
	fmt.Fprintf(w, "%s\n", t.Gray(strings.Join(clean, "  ·  ")))
}

// Reply prints an assistant response: the first line uses a response marker,
// continuation lines use a left rule.
func (t *Theme) Reply(w io.Writer, text string) {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	for i, line := range lines {
		if i == 0 {
			fmt.Fprintf(w, "%s %s\n", t.Green("⏺"), line)
			continue
		}
		fmt.Fprintf(w, "%s %s\n", t.Gray("│"), line)
	}
}

// Tool prints a compact tool call line.
func (t *Theme) Tool(w io.Writer, tool, summary string) {
	if strings.TrimSpace(summary) == "" {
		fmt.Fprintf(w, "  %s %s\n", t.Cyan("●"), t.Bold(tool))
		return
	}
	fmt.Fprintf(w, "  %s %s %s\n", t.Cyan("●"), t.Bold(tool), t.Gray(summary))
}

// Status prints the one-line turn summary.
func (t *Theme) Status(w io.Writer, text string) {
	fmt.Fprintf(w, "%s\n", t.Gray(text))
}

// Spinner shows a small activity indicator while a turn runs.
type Spinner struct {
	mu      sync.Mutex
	stop    chan struct{}
	done    chan struct{}
	out     io.Writer
	label   string
	started time.Time
	active  bool
	theme   *Theme
}

// StartSpinner begins rendering frames to out. It is a no-op when disabled.
func StartSpinner(out io.Writer, label string, enabled bool, theme *Theme) *Spinner {
	s := &Spinner{out: out, label: label, started: time.Now(), theme: theme}
	if !enabled {
		return s
	}
	s.stop = make(chan struct{})
	s.done = make(chan struct{})
	s.active = true
	go s.loop()
	return s
}

func (s *Spinner) loop() {
	defer close(s.done)
	frames := []string{"|", "/", "-", "\\"}
	i := 0
	ticker := time.NewTicker(120 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-s.stop:
			fmt.Fprint(s.out, "\r\x1b[2K")
			return
		case <-ticker.C:
			s.mu.Lock()
			label := s.label
			s.mu.Unlock()
			elapsed := int(time.Since(s.started).Seconds())
			frame := frames[i%len(frames)]
			if s.theme != nil {
				frame = s.theme.Cyan(frame)
			}
			fmt.Fprintf(s.out, "\r\x1b[2K%s %s %ds", frame, label, elapsed)
			i++
		}
	}
}

// Stop clears the spinner.
func (s *Spinner) Stop() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if !s.active {
		s.mu.Unlock()
		return
	}
	s.active = false
	close(s.stop)
	s.mu.Unlock()
	<-s.done
}

// SetLabel changes the spinner label for the next frame.
func (s *Spinner) SetLabel(label string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.label = label
	s.mu.Unlock()
}
