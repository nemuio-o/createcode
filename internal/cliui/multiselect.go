package cliui

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// MultiSelect shows a list where Space toggles items and Enter confirms. It
// requires at least one selected item. A cancelled picker returns io.EOF.
func MultiSelect(t *Terminal, title string, items []Item) ([]int, error) {
	return multiSelect(t, title, items, true)
}

// MultiSelectOptional is MultiSelect that allows confirming with no selection,
// for a caller that offers an alternative free-text answer.
func MultiSelectOptional(t *Terminal, title string, items []Item) ([]int, error) {
	return multiSelect(t, title, items, false)
}

func multiSelect(t *Terminal, title string, items []Item, requireOne bool) ([]int, error) {
	if t == nil {
		return nil, io.EOF
	}
	if !t.Interactive() {
		return multiSelectPlain(t, title, items, requireOne)
	}
	if err := t.EnterRaw(); err != nil {
		return nil, err
	}
	defer t.LeaveRaw()
	return multiSelectKeys(bufio.NewReader(t.In), t, title, items, requireOne)
}

// multiSelectKeys is the key-driven core, separated so it can be tested with
// scripted input.
func multiSelectKeys(reader *bufio.Reader, t *Terminal, title string, items []Item, requireOne bool) ([]int, error) {
	cursor := 0
	chosen := make([]bool, len(items))
	lastLines := 0
	render := func() {
		if lastLines > 0 {
			fmt.Fprintf(t.Out, "\x1b[%dA", lastLines)
		}
		fmt.Fprint(t.Out, "\r\x1b[0J")
		theme := t.Theme()
		lines := []string{theme.Bold(title) + "  " + theme.Dim("· Space toggles · Enter confirms")}
		ruleWidth := t.Width() - 4
		if ruleWidth > 72 {
			ruleWidth = 72
		}
		if ruleWidth < 20 {
			ruleWidth = 20
		}
		lines = append(lines, theme.Dim(strings.Repeat("─", ruleWidth)))
		for i, item := range items {
			box := "[ ]"
			if chosen[i] {
				box = "[x]"
			}
			marker := "  "
			label := item.Label
			if i == cursor {
				marker = theme.Cyan("› ")
				label = theme.Bold(label)
			}
			line := " " + marker + box + " " + label
			if item.Detail != "" {
				pad := t.Width() - visibleLen(line) - visibleLen(item.Detail) - 4
				if pad < 2 {
					pad = 2
				}
				line += strings.Repeat(" ", pad) + theme.Dim(item.Detail)
			}
			lines = append(lines, line)
		}
		lines = append(lines, theme.Dim(strings.Repeat("─", ruleWidth)))
		lines = append(lines, theme.Dim("↑/↓ move · Esc cancel"))
		fmt.Fprint(t.Out, strings.Join(lines, "\n"))
		lastLines = len(lines) - 1
	}
	clear := func() {
		if lastLines > 0 {
			fmt.Fprintf(t.Out, "\x1b[%dA", lastLines)
		}
		fmt.Fprint(t.Out, "\r\x1b[0J")
	}
	render()
	for {
		ev, err := decodeKey(reader)
		if err != nil {
			clear()
			return nil, io.EOF
		}
		switch ev.code {
		case keyEnter:
			selected := make([]int, 0, len(items))
			for i, on := range chosen {
				if on {
					selected = append(selected, i)
				}
			}
			if len(selected) == 0 && requireOne {
				continue
			}
			clear()
			return selected, nil
		case keyEsc, keyCtrlC:
			clear()
			return nil, io.EOF
		case keyUp:
			if cursor > 0 {
				cursor--
			}
		case keyDown:
			if cursor < len(items)-1 {
				cursor++
			}
		case keyRune:
			if ev.r == ' ' {
				chosen[cursor] = !chosen[cursor]
			}
		}
		render()
	}
}

func multiSelectPlain(t *Terminal, title string, items []Item, requireOne bool) ([]int, error) {
	out := t.Out
	fmt.Fprintln(out, title)
	for i, item := range items {
		fmt.Fprintf(out, "  %2d) %-32s %s\n", i+1, item.Label, item.Detail)
	}
	fmt.Fprint(out, "select numbers comma-separated (blank cancels): ")
	line, err := bufio.NewReader(t.In).ReadString('\n')
	if err != nil && line == "" {
		return nil, io.EOF
	}
	value := strings.TrimSpace(line)
	if value == "" {
		return nil, io.EOF
	}
	selected := make([]int, 0, len(items))
	seen := make(map[int]bool, len(items))
	for _, part := range strings.Split(value, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n < 1 || n > len(items) {
			return nil, fmt.Errorf("invalid selection %q", part)
		}
		if !seen[n-1] {
			seen[n-1] = true
			selected = append(selected, n-1)
		}
	}
	if len(selected) == 0 && requireOne {
		return nil, io.EOF
	}
	return selected, nil
}
