package cliui

import (
	"bufio"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Action is the non-text outcome of a prompt read.
type Action int

const (
	ActionSubmit Action = iota
	ActionEOF
	ActionInterrupt
	ActionModeCycle
	ActionModelPicker
	ActionSessionPicker
)

type keyCode int

const (
	keyRune keyCode = iota
	keyEnter
	keyNewline
	keyBackspace
	keyDelete
	keyLeft
	keyRight
	keyUp
	keyDown
	keyHome
	keyEnd
	keyTab
	keyShiftTab
	keyEsc
	keyCtrlC
	keyCtrlD
	keyCtrlA
	keyCtrlE
	keyCtrlK
	keyCtrlU
	keyCtrlW
	keyCtrlS
	keyAltP
)

type keyEvent struct {
	code keyCode
	r    rune
}

var ansiPattern = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func visibleLen(s string) int {
	return utf8.RuneCountInString(ansiPattern.ReplaceAllString(s, ""))
}

// Editor is a raw-mode line editor with history, cursor movement and slash
// command completion.
type Editor struct {
	term    *Terminal
	history *History
	slash   []string
	out     io.Writer
	reader  *bufio.Reader
}

// NewEditor builds an editor for the terminal.
func NewEditor(term *Terminal, history *History, slash []string) *Editor {
	return &Editor{term: term, history: history, slash: slash, out: term.Out}
}

// ReadLine reads one prompt. It restores the terminal mode before returning.
func (e *Editor) ReadLine(prompt string) (string, Action, error) {
	if err := e.term.EnterRaw(); err != nil {
		return "", ActionEOF, err
	}
	defer e.term.LeaveRaw()
	if e.reader == nil {
		e.reader = bufio.NewReader(e.term.In)
	}
	reader := e.reader
	var buf []rune
	cur := 0

	render := func() {
		e.redraw(prompt, buf, cur)
	}
	submit := func() (string, Action, error) {
		e.cursorToBlockEnd(prompt, buf, cur)
		fmt.Fprintln(e.out)
		return string(buf), ActionSubmit, nil
	}
	stop := func(action Action) (string, Action, error) {
		e.clearBlock(prompt, buf, cur)
		return "", action, nil
	}
	insert := func(r rune) {
		buf = append(buf[:cur], append([]rune{r}, buf[cur:]...)...)
		cur++
	}

	render()
	for {
		ev, err := decodeKey(reader)
		if err != nil {
			return stop(ActionEOF)
		}
		switch ev.code {
		case keyEnter:
			text := string(buf)
			e.history.Add(text)
			return submit()
		case keyNewline:
			insert('\n')
		case keyBackspace:
			if cur > 0 {
				buf = append(buf[:cur-1], buf[cur:]...)
				cur--
			}
		case keyDelete:
			if cur < len(buf) {
				buf = append(buf[:cur], buf[cur+1:]...)
			}
		case keyLeft:
			if cur > 0 {
				cur--
			}
		case keyRight:
			if cur < len(buf) {
				cur++
			}
		case keyHome, keyCtrlA:
			cur = 0
		case keyEnd, keyCtrlE:
			cur = len(buf)
		case keyUp:
			line := e.history.Prev(string(buf))
			buf = []rune(line)
			cur = len(buf)
		case keyDown:
			line := e.history.Next()
			buf = []rune(line)
			cur = len(buf)
		case keyCtrlK:
			buf = buf[:cur]
		case keyCtrlU:
			buf = buf[cur:]
			cur = 0
		case keyCtrlW:
			start := cur
			for start > 0 && buf[start-1] == ' ' {
				start--
			}
			for start > 0 && buf[start-1] != ' ' {
				start--
			}
			buf = append(buf[:start], buf[cur:]...)
			cur = start
		case keyCtrlC:
			return stop(ActionInterrupt)
		case keyCtrlD:
			if len(buf) == 0 {
				return stop(ActionEOF)
			}
			if cur < len(buf) {
				buf = append(buf[:cur], buf[cur+1:]...)
			}
		case keyCtrlS:
			return stop(ActionSessionPicker)
		case keyAltP:
			return stop(ActionModelPicker)
		case keyShiftTab:
			return stop(ActionModeCycle)
		case keyTab:
			e.completeSlash(&buf, &cur)
		case keyEsc:
			buf = buf[:0]
			cur = 0
		case keyRune:
			insert(ev.r)
		default:
			// Ignore unknown keys.
		}
		render()
	}
}

func (e *Editor) completeSlash(buf *[]rune, cur *int) bool {
	text := string(*buf)
	if !strings.HasPrefix(text, "/") || strings.ContainsAny(text, " \n") {
		return false
	}
	matches := make([]string, 0, len(e.slash))
	for _, cmd := range e.slash {
		if strings.HasPrefix(cmd, text) {
			matches = append(matches, cmd)
		}
	}
	if len(matches) == 0 {
		return false
	}
	completion := matches[0]
	if len(matches) > 1 {
		completion = longestCommonPrefix(matches)
		if len(completion) <= len(text) {
			return false
		}
	}
	// Only append a space when the completion is unambiguous. With several
	// matches (/mode vs /model) the operator can keep typing the next letter.
	if len(matches) == 1 && !strings.HasSuffix(completion, " ") {
		completion += " "
	}
	*buf = []rune(completion)
	*cur = len(*buf)
	return true
}

func longestCommonPrefix(values []string) string {
	if len(values) == 0 {
		return ""
	}
	prefix := values[0]
	for _, value := range values[1:] {
		for !strings.HasPrefix(value, prefix) {
			prefix = prefix[:len(prefix)-1]
			if prefix == "" {
				return ""
			}
		}
	}
	return prefix
}

func cursorRowCol(buf []rune, cur int) (row, col int) {
	before := string(buf[:cur])
	row = strings.Count(before, "\n")
	last := before
	if idx := strings.LastIndex(before, "\n"); idx >= 0 {
		last = before[idx+1:]
	}
	col = utf8.RuneCountInString(last)
	return row, col
}

func (e *Editor) redraw(prompt string, buf []rune, cur int) {
	row, _ := cursorRowCol(buf, cur)
	if row > 0 {
		fmt.Fprintf(e.out, "\x1b[%dA", row)
	}
	fmt.Fprint(e.out, "\r\x1b[0J")
	fmt.Fprint(e.out, prompt+string(buf))
	total := strings.Count(string(buf), "\n")
	if above := total - row; above > 0 {
		fmt.Fprintf(e.out, "\x1b[%dA", above)
	}
	fmt.Fprint(e.out, "\r")
	_, col := cursorRowCol(buf, cur)
	if row == 0 {
		col += visibleLen(prompt)
	}
	if col > 0 {
		fmt.Fprintf(e.out, "\x1b[%dC", col)
	}
}

func (e *Editor) cursorToBlockEnd(prompt string, buf []rune, cur int) {
	row, _ := cursorRowCol(buf, cur)
	total := strings.Count(string(buf), "\n")
	if below := total - row; below > 0 {
		fmt.Fprintf(e.out, "\x1b[%dB", below)
	}
	fmt.Fprint(e.out, "\r")
	_ = prompt
}

func (e *Editor) clearBlock(prompt string, buf []rune, cur int) {
	row, _ := cursorRowCol(buf, cur)
	if row > 0 {
		fmt.Fprintf(e.out, "\x1b[%dA", row)
	}
	fmt.Fprint(e.out, "\r\x1b[0J")
	_ = prompt
}

func decodeKey(reader *bufio.Reader) (keyEvent, error) {
	r, _, err := reader.ReadRune()
	if err != nil {
		return keyEvent{}, err
	}
	switch r {
	case '\r':
		return keyEvent{code: keyEnter}, nil
	case '\n':
		return keyEvent{code: keyNewline}, nil
	case 127, 8:
		return keyEvent{code: keyBackspace}, nil
	case 3:
		return keyEvent{code: keyCtrlC}, nil
	case 4:
		return keyEvent{code: keyCtrlD}, nil
	case 1:
		return keyEvent{code: keyCtrlA}, nil
	case 5:
		return keyEvent{code: keyCtrlE}, nil
	case 11:
		return keyEvent{code: keyCtrlK}, nil
	case 21:
		return keyEvent{code: keyCtrlU}, nil
	case 23:
		return keyEvent{code: keyCtrlW}, nil
	case 19:
		return keyEvent{code: keyCtrlS}, nil
	case 9:
		return keyEvent{code: keyTab}, nil
	case 27:
		return decodeEscape(reader)
	default:
		return keyEvent{code: keyRune, r: r}, nil
	}
}

func decodeEscape(reader *bufio.Reader) (keyEvent, error) {
	b, err := reader.ReadByte()
	if err != nil {
		return keyEvent{code: keyEsc}, nil
	}
	switch b {
	case '[':
		next, err := reader.ReadByte()
		if err != nil {
			return keyEvent{code: keyEsc}, nil
		}
		switch next {
		case 'A':
			return keyEvent{code: keyUp}, nil
		case 'B':
			return keyEvent{code: keyDown}, nil
		case 'C':
			return keyEvent{code: keyRight}, nil
		case 'D':
			return keyEvent{code: keyLeft}, nil
		case 'H':
			return keyEvent{code: keyHome}, nil
		case 'F':
			return keyEvent{code: keyEnd}, nil
		case 'Z':
			return keyEvent{code: keyShiftTab}, nil
		case '3':
			_, _ = reader.ReadByte()
			return keyEvent{code: keyDelete}, nil
		case '1', '4', '7', '8':
			_, _ = reader.ReadByte()
			if next == '1' || next == '7' {
				return keyEvent{code: keyHome}, nil
			}
			return keyEvent{code: keyEnd}, nil
		}
		return keyEvent{code: keyEsc}, nil
	case 'O':
		next, err := reader.ReadByte()
		if err != nil {
			return keyEvent{code: keyEsc}, nil
		}
		if next == 'H' {
			return keyEvent{code: keyHome}, nil
		}
		if next == 'F' {
			return keyEvent{code: keyEnd}, nil
		}
		return keyEvent{code: keyEsc}, nil
	case 'p', 'P':
		return keyEvent{code: keyAltP}, nil
	default:
		_ = reader.UnreadByte()
		return keyEvent{code: keyEsc}, nil
	}
}
