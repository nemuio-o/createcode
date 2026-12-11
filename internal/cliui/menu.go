package cliui

import (
	"bufio"
	"fmt"
	"strconv"
	"strings"
)

// Item is one row in a picker. Header rows are rendered as group labels and
// cannot be selected.
type Item struct {
	Label   string
	Detail  string
	Header  bool
	Current bool
}

// Select shows a filterable list of labels.
func Select(t *Terminal, title string, labels []string) (int, error) {
	items := make([]Item, len(labels))
	for i, label := range labels {
		items[i] = Item{Label: label}
	}
	return SelectItems(t, title, items)
}

// SelectItems shows a filterable, grouped picker. It returns the index into
// items, or -1 when cancelled.
func SelectItems(t *Terminal, title string, items []Item) (int, error) {
	if len(items) == 0 {
		return -1, nil
	}
	if t == nil || !t.Interactive() {
		return selectPlainItems(t, title, items)
	}
	if err := t.EnterRaw(); err != nil {
		return -1, err
	}
	defer t.LeaveRaw()

	reader := bufio.NewReader(t.In)
	query := ""
	selected := 0
	lastLines := 0

	visible := func() ([]int, []int) {
		return filterItems(items, query)
	}

	render := func() {
		if lastLines > 0 {
			fmt.Fprintf(t.Out, "\x1b[%dA", lastLines)
		}
		fmt.Fprint(t.Out, "\r\x1b[0J")
		theme := t.Theme()
		rows, selectable := visible()
		if selected >= len(selectable) {
			selected = len(selectable) - 1
		}
		if selected < 0 {
			selected = 0
		}
		lines := []string{theme.Bold(title) + "  " + theme.Dim(fmt.Sprintf("· %d items", len(selectable)))}
		ruleWidth := t.Width() - 4
		if ruleWidth > 72 {
			ruleWidth = 72
		}
		if ruleWidth < 20 {
			ruleWidth = 20
		}
		lines = append(lines, theme.Dim(strings.Repeat("─", ruleWidth)))
		if query != "" {
			lines = append(lines, theme.Dim("filter › ")+query)
		}
		const window = 16
		start, end := 0, len(rows)
		if len(rows) > window {
			pos := 0
			if len(selectable) > 0 {
				pos = selectable[selected]
			}
			start = pos - window/2
			if start < 0 {
				start = 0
			}
			end = start + window
			if end > len(rows) {
				end = len(rows)
				start = end - window
			}
		}
		if start > 0 {
			lines = append(lines, theme.Dim("  …"))
		}
		selectedRow := -1
		if len(selectable) > 0 {
			selectedRow = selectable[selected]
		}
		width := t.Width()
		for pos := start; pos < end; pos++ {
			idx := rows[pos]
			item := items[idx]
			if item.Header {
				label := "── " + item.Label + " "
				if pad := 60 - len([]rune(item.Label)); pad > 0 {
					label += strings.Repeat("─", pad)
				}
				lines = append(lines, theme.Dim(label))
				continue
			}
			marker := "  "
			label := item.Label
			if pos == selectedRow {
				marker = theme.Cyan("› ")
				label = theme.Bold(item.Label)
			}
			current := " "
			if item.Current {
				current = theme.Green("●")
			}
			line := " " + marker + current + " " + label
			if item.Detail != "" {
				pad := width - visibleLen(line) - visibleLen(item.Detail) - 4
				if pad < 2 {
					pad = 2
				}
				line += strings.Repeat(" ", pad) + theme.Dim(item.Detail)
			}
			lines = append(lines, line)
		}
		if end < len(rows) {
			lines = append(lines, theme.Dim("  …"))
		}
		lines = append(lines, theme.Dim(strings.Repeat("─", ruleWidth)))
		lines = append(lines, theme.Dim("type to filter · ↑/↓ move · Enter select · Esc cancel"))
		fmt.Fprint(t.Out, strings.Join(lines, "\n"))
		lastLines = len(lines) - 1
	}

	clear := func() {
		if lastLines > 0 {
			fmt.Fprintf(t.Out, "\x1b[%dA", lastLines)
		}
		fmt.Fprint(t.Out, "\r\x1b[0J")
	}

	// Open on the current item so the picker window shows the active choice.
	if rows, selectable := visible(); len(selectable) > 0 {
		for i, pos := range selectable {
			if items[rows[pos]].Current {
				selected = i
				break
			}
		}
	}
	render()
	for {
		ev, err := decodeKey(reader)
		if err != nil {
			clear()
			return -1, nil
		}
		switch ev.code {
		case keyEnter:
			rows, selectable := visible()
			clear()
			if len(selectable) == 0 {
				return -1, nil
			}
			if selected >= len(selectable) {
				selected = len(selectable) - 1
			}
			return rows[selectable[selected]], nil
		case keyEsc, keyCtrlC:
			clear()
			return -1, nil
		case keyUp:
			if selected > 0 {
				selected--
			}
		case keyDown:
			if _, selectable := visible(); selected < len(selectable)-1 {
				selected++
			}
		case keyBackspace:
			if query != "" {
				runes := []rune(query)
				query = string(runes[:len(runes)-1])
				selected = 0
			}
		case keyRune:
			query += string(ev.r)
			selected = 0
		case keyCtrlU:
			query = ""
			selected = 0
		}
		render()
	}
}

// filterItems returns the visible row indices and the positions within rows
// that can be selected. Group headers stay in front of their matching items.
func filterItems(items []Item, query string) ([]int, []int) {
	needle := strings.ToLower(strings.TrimSpace(query))
	rows := make([]int, 0, len(items))
	selectable := make([]int, 0, len(items))
	i := 0
	for i < len(items) {
		header := -1
		if items[i].Header {
			header = i
			i++
		}
		group := make([]int, 0, 8)
		for i < len(items) && !items[i].Header {
			item := items[i]
			match := needle == "" ||
				strings.Contains(strings.ToLower(item.Label), needle) ||
				strings.Contains(strings.ToLower(item.Detail), needle)
			if match {
				group = append(group, i)
			}
			i++
		}
		if len(group) == 0 {
			continue
		}
		if header >= 0 {
			rows = append(rows, header)
		}
		for _, idx := range group {
			rows = append(rows, idx)
			selectable = append(selectable, len(rows)-1)
		}
	}
	return rows, selectable
}

func selectPlainItems(t *Terminal, title string, items []Item) (int, error) {
	out := t.Out
	fmt.Fprintln(out, title)
	indices := make([]int, 0, len(items))
	for i, item := range items {
		if item.Header {
			fmt.Fprintf(out, "  ── %s\n", item.Label)
			continue
		}
		indices = append(indices, i)
		marker := " "
		if item.Current {
			marker = "*"
		}
		fmt.Fprintf(out, "  %s %2d) %-32s %s\n", marker, len(indices), item.Label, item.Detail)
	}
	fmt.Fprint(out, "select number (blank cancels): ")
	reader := bufio.NewReader(t.In)
	line, err := reader.ReadString('\n')
	if err != nil && line == "" {
		return -1, nil
	}
	value := strings.TrimSpace(line)
	if value == "" {
		return -1, nil
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 || n > len(indices) {
		return -1, fmt.Errorf("invalid selection %q", value)
	}
	return indices[n-1], nil
}
