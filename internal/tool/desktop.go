package tool

// The desktop tool lets the model see and drive desktop apps on Windows. It is
// off by default: the settings must turn it on (desktopControl) and name at
// least one allowed executable (desktopAllowedApps). Every action needs
// approval, and anything outside the allow-list is refused before an OS call is
// made. The platform calls sit behind desktopBackend so the safety rules can be
// tested on any OS with a fake.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nemuio-o/createcode/internal/config"
)

const (
	desktopMaxWindows = 200
	desktopMaxText    = 4000
	desktopMaxShot    = 16 << 20
)

// desktopOwnProcesses are the process image names CreateCode runs as. Windows
// whose process matches one of these are never acted on.
var desktopOwnProcesses = []string{"createcode", "createcode.exe", "createcode-desktop", "createcode-desktop.exe"}

// desktopWindow is one top-level window as listed and checked.
type desktopWindow struct {
	Title   string `json:"title"`
	Process string `json:"process"`
}

// desktopBackend is the platform surface the tool drives. Tests inject a fake.
type desktopBackend interface {
	Windows(ctx context.Context) ([]desktopWindow, error)
	Foreground(ctx context.Context) (desktopWindow, error)
	WindowAt(ctx context.Context, x, y int) (desktopWindow, error)
	Focus(ctx context.Context, title string) (desktopWindow, error)
	Click(ctx context.Context, x, y int) error
	TypeText(ctx context.Context, text string) error
	Key(ctx context.Context, combo string) error
	Screenshot(ctx context.Context, path, window string) (string, error)
}

// DesktopTool drives desktop apps. Enabled and AllowedApps come from settings;
// the zero value is disabled.
type DesktopTool struct {
	WS          *Workspace
	Enabled     bool
	AllowedApps []string
	Backend     desktopBackend
}

func (DesktopTool) Name() string { return "desktop" }
func (DesktopTool) Description() string {
	return "See and drive desktop apps on Windows: action=windows (list allowed windows), focus (bring an allowed window forward by title), click (x,y inside an allowed window), type (text into the focused allowed window), key (a combo such as ctrl+s), screenshot (an allowed window, or the whole screen; saved in the workspace like browser screenshots). Off unless enabled in settings; only executables in the allow-list are touched, and every call needs approval."
}
func (DesktopTool) RequiresApproval() bool { return true }
func (DesktopTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{
"action":{"type":"string","enum":["windows","focus","click","type","key","screenshot"]},
"window":{"type":"string","description":"window title substring for focus and screenshot"},
"output":{"type":"string","description":"workspace-relative PNG path for screenshot (default desktop.png)"},
"x":{"type":"integer"},"y":{"type":"integer"},
"text":{"type":"string"},"key":{"type":"string","description":"key combo, e.g. ctrl+s, alt+tab, enter"}
},"required":["action"]}`)
}

type desktopArgs struct {
	Action string
	Window string
	Output string
	X, Y   int
	HasXY  bool
	Text   string
	Key    string
}

func parseDesktopArgs(raw json.RawMessage) (desktopArgs, error) {
	var in struct {
		Action string `json:"action"`
		Window string `json:"window"`
		Output string `json:"output"`
		X      *int   `json:"x"`
		Y      *int   `json:"y"`
		Text   string `json:"text"`
		Key    string `json:"key"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return desktopArgs{}, err
	}
	a := desktopArgs{
		Action: strings.ToLower(strings.TrimSpace(in.Action)),
		Window: strings.TrimSpace(in.Window),
		Output: strings.TrimSpace(in.Output),
		Text:   in.Text,
		Key:    strings.TrimSpace(in.Key),
	}
	if in.X != nil || in.Y != nil {
		if in.X == nil || in.Y == nil {
			return desktopArgs{}, errors.New("click needs both x and y")
		}
		a.X, a.Y, a.HasXY = *in.X, *in.Y, true
	}
	switch a.Action {
	case "windows", "screenshot", "focus":
	case "click":
		if !a.HasXY {
			return desktopArgs{}, errors.New("click needs x and y")
		}
	case "type":
		if a.Text == "" {
			return desktopArgs{}, errors.New("type needs text")
		}
		if len(a.Text) > desktopMaxText {
			return desktopArgs{}, fmt.Errorf("text is too long (%d > %d bytes)", len(a.Text), desktopMaxText)
		}
	case "key":
		if a.Key == "" {
			return desktopArgs{}, errors.New("key needs a key combo such as ctrl+s or enter")
		}
		if _, err := parseDesktopCombo(a.Key); err != nil {
			return desktopArgs{}, err
		}
	default:
		return desktopArgs{}, fmt.Errorf("unknown desktop action %q (want windows, focus, click, type, key, or screenshot)", a.Action)
	}
	return a, nil
}

// desktopAllows reports whether process is in the allow-list. Matching ignores
// case and an optional ".exe".
func desktopAllows(allowed []string, process string) bool {
	p := desktopProcKey(process)
	if p == "" {
		return false
	}
	for _, a := range allowed {
		if desktopProcKey(a) == p {
			return true
		}
	}
	return false
}

func desktopProcKey(name string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".exe")
}

func isDesktopOwnProcess(process string) bool {
	p := strings.ToLower(strings.TrimSpace(process))
	for _, own := range desktopOwnProcesses {
		if p == strings.ToLower(own) {
			return true
		}
	}
	return false
}

// desktopWindowGate refuses CreateCode's own window and apps off the list.
func desktopWindowGate(allowed []string, process string) error {
	if isDesktopOwnProcess(process) {
		return errors.New("refusing to act on CreateCode's own window")
	}
	if !desktopAllows(allowed, process) {
		return fmt.Errorf("refusing to act on %q: it is not in the desktop allowed apps setting", strings.TrimSpace(process))
	}
	return nil
}

// NormalizeDesktopApps trims, de-duplicates (ignoring case and ".exe") and
// sorts a process list.
func NormalizeDesktopApps(apps []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(apps))
	for _, a := range apps {
		n := strings.TrimSpace(a)
		if n == "" {
			continue
		}
		key := desktopProcKey(n)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, n)
	}
	return out
}

// desktopTools returns the desktop tool only when settings enable it and name
// at least one app, so a project never sees it by default.
func desktopTools(ws *Workspace) []Tool {
	root := ""
	if ws != nil {
		root = ws.Root
	}
	cfg, err := config.SettingsFor(root)
	if err != nil || !cfg.DesktopControl {
		return nil
	}
	apps := NormalizeDesktopApps(cfg.DesktopAllowedApps)
	if len(apps) == 0 {
		return nil
	}
	return []Tool{DesktopTool{WS: ws, Enabled: true, AllowedApps: apps}}
}

func (t DesktopTool) requireBackend() (desktopBackend, error) {
	if t.Backend != nil {
		return t.Backend, nil
	}
	return platformDesktopBackend(t.AllowedApps)
}

func (t DesktopTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	a, err := parseDesktopArgs(raw)
	if err != nil {
		return Result{}, err
	}
	if !t.Enabled {
		return Result{}, errors.New("the desktop tool is off: enable desktopControl and name allowed apps in settings")
	}
	if len(t.AllowedApps) == 0 {
		return Result{}, errors.New("the desktop tool is off: allow at least one app in the desktop allowed apps setting")
	}
	backend, err := t.requireBackend()
	if err != nil {
		return Result{}, err
	}
	switch a.Action {
	case "windows":
		wins, err := backend.Windows(ctx)
		if err != nil {
			return Result{}, err
		}
		return desktopWindowsResult(t.allowedWindows(wins)), nil
	case "focus":
		return t.focus(ctx, backend, a)
	case "screenshot":
		return t.screenshot(ctx, backend, a)
	case "click":
		return t.click(ctx, backend, a)
	case "type":
		return t.typeText(ctx, backend, a)
	case "key":
		return t.key(ctx, backend, a)
	}
	return Result{}, fmt.Errorf("unknown desktop action %q", a.Action)
}

func (t DesktopTool) focus(ctx context.Context, backend desktopBackend, a desktopArgs) (Result, error) {
	if a.Window == "" {
		return Result{}, errors.New("focus needs window (a title substring)")
	}
	wins, err := backend.Windows(ctx)
	if err != nil {
		return Result{}, err
	}
	win, err := t.pickWindow(wins, a.Window)
	if err != nil {
		return Result{}, err
	}
	if _, err := backend.Focus(ctx, win.Title); err != nil {
		return Result{}, err
	}
	return Result{Title: "desktop focus", Output: "focused " + windowLabel(win)}, nil
}

func (t DesktopTool) screenshot(ctx context.Context, backend desktopBackend, a desktopArgs) (Result, error) {
	rel := a.Output
	if rel == "" {
		rel = "desktop.png"
	}
	if filepath.Ext(rel) == "" {
		rel += ".png"
	}
	if t.WS == nil {
		return Result{}, errors.New("desktop screenshot needs a workspace")
	}
	abs, err := t.WS.Resolve(rel)
	if err != nil {
		return Result{}, err
	}
	if err := t.WS.checkDenied(abs); err != nil {
		return Result{}, err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return Result{}, err
	}
	t.WS.recordBefore(abs)

	banner := ""
	window := ""
	if a.Window != "" {
		wins, err := backend.Windows(ctx)
		if err != nil {
			return Result{}, err
		}
		win, err := t.pickWindow(wins, a.Window)
		if err != nil {
			return Result{}, err
		}
		window = win.Title
	}
	name, err := backend.Screenshot(ctx, abs, window)
	if err != nil {
		return Result{}, err
	}
	if name != "" {
		banner = "window: " + name + "\n"
	}
	if fi, err := os.Stat(abs); err == nil && fi.Size() > desktopMaxShot {
		_ = os.Remove(abs)
		return Result{}, fmt.Errorf("screenshot is too large (%d bytes > %d)", fi.Size(), desktopMaxShot)
	}
	t.WS.recordAfterOp(abs, "write")
	return Result{Title: "desktop screenshot", Output: banner + "wrote " + filepath.ToSlash(rel)}, nil
}

func (t DesktopTool) click(ctx context.Context, backend desktopBackend, a desktopArgs) (Result, error) {
	target, err := backend.WindowAt(ctx, a.X, a.Y)
	if err != nil {
		return Result{}, err
	}
	if err := desktopWindowGate(t.AllowedApps, target.Process); err != nil {
		return Result{}, fmt.Errorf("refusing to click at %d,%d: %w", a.X, a.Y, err)
	}
	if err := backend.Click(ctx, a.X, a.Y); err != nil {
		return Result{}, err
	}
	return Result{Title: "desktop click", Output: fmt.Sprintf("clicked %d,%d in %s", a.X, a.Y, windowLabel(target))}, nil
}

func (t DesktopTool) typeText(ctx context.Context, backend desktopBackend, a desktopArgs) (Result, error) {
	fg, err := backend.Foreground(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("nothing is focused in an app to type into: %w", err)
	}
	if err := desktopWindowGate(t.AllowedApps, fg.Process); err != nil {
		return Result{}, err
	}
	if err := backend.TypeText(ctx, a.Text); err != nil {
		return Result{}, err
	}
	return Result{Title: "desktop type", Output: fmt.Sprintf("typed %d characters", len([]rune(a.Text)))}, nil
}

func (t DesktopTool) key(ctx context.Context, backend desktopBackend, a desktopArgs) (Result, error) {
	fg, err := backend.Foreground(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("nothing is focused to send a key to: %w", err)
	}
	if err := desktopWindowGate(t.AllowedApps, fg.Process); err != nil {
		return Result{}, err
	}
	if err := backend.Key(ctx, a.Key); err != nil {
		return Result{}, err
	}
	return Result{Title: "desktop key", Output: "pressed " + strings.ToLower(a.Key)}, nil
}

func windowLabel(w desktopWindow) string {
	if strings.TrimSpace(w.Title) == "" {
		return w.Process
	}
	return w.Title + " (" + w.Process + ")"
}

func (t DesktopTool) pickWindow(wins []desktopWindow, want string) (desktopWindow, error) {
	needle := strings.ToLower(strings.TrimSpace(want))
	var matches []desktopWindow
	for _, w := range wins {
		if desktopWindowGate(t.AllowedApps, w.Process) != nil {
			continue
		}
		if strings.Contains(strings.ToLower(w.Title), needle) {
			matches = append(matches, w)
		}
	}
	switch len(matches) {
	case 0:
		return desktopWindow{}, fmt.Errorf("no allowed window matches %q (allowed apps: %s)", want, strings.Join(t.AllowedApps, ", "))
	case 1:
		return matches[0], nil
	default:
		names := make([]string, 0, len(matches))
		for _, w := range matches {
			names = append(names, fmt.Sprintf("%q (%s)", w.Title, w.Process))
		}
		return desktopWindow{}, fmt.Errorf("%q matches %d windows: %s; make the title more specific", want, len(matches), strings.Join(names, ", "))
	}
}

func (t DesktopTool) allowedWindows(wins []desktopWindow) []desktopWindow {
	out := make([]desktopWindow, 0, len(wins))
	for _, w := range wins {
		if desktopWindowGate(t.AllowedApps, w.Process) == nil {
			out = append(out, w)
		}
	}
	return out
}

func desktopWindowsResult(wins []desktopWindow) Result {
	if len(wins) == 0 {
		return Result{Title: "desktop windows", Output: "(no allowed windows)"}
	}
	var b strings.Builder
	for i, w := range wins {
		if i >= desktopMaxWindows {
			fmt.Fprintf(&b, "... (%d more)\n", len(wins)-desktopMaxWindows)
			break
		}
		fmt.Fprintf(&b, "%s - %s\n", w.Title, w.Process)
	}
	return Result{Title: "desktop windows", Output: strings.TrimRight(b.String(), "\n")}
}

// desktopKeys maps a key name to a Windows virtual-key code. It is shared with
// the per-OS driver so combos are parsed (and tested) on every platform.
var desktopKeys = map[string]uint16{
	"ctrl": 0x11, "control": 0x11, "shift": 0x10, "alt": 0x12, "win": 0x5B, "meta": 0x5B,
	"enter": 0x0D, "return": 0x0D, "tab": 0x09, "esc": 0x1B, "escape": 0x1B, "space": 0x20,
	"backspace": 0x08, "delete": 0x2E, "del": 0x2E, "insert": 0x2D, "home": 0x24, "end": 0x23,
	"pageup": 0x21, "pgup": 0x21, "pagedown": 0x22, "pgdn": 0x22,
	"left": 0x25, "up": 0x26, "right": 0x27, "down": 0x28,
	"f1": 0x70, "f2": 0x71, "f3": 0x72, "f4": 0x73, "f5": 0x74, "f6": 0x75,
	"f7": 0x76, "f8": 0x77, "f9": 0x78, "f10": 0x79, "f11": 0x7A, "f12": 0x7B,
}

// desktopKeyCombo is a parsed key combination.
type desktopKeyCombo struct {
	Modifiers []uint16
	Key       uint16
}

// parseDesktopCombo parses "ctrl+shift+s", "enter", or a single character into
// virtual-key codes. It is pure, so argument parsing is testable on any OS.
func parseDesktopCombo(combo string) (desktopKeyCombo, error) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(combo)), "+")
	var out desktopKeyCombo
	for i, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return desktopKeyCombo{}, fmt.Errorf("empty part in key combo %q", combo)
		}
		code, ok := desktopKeys[part]
		if !ok && len([]rune(part)) == 1 {
			r := []rune(part)[0]
			code = uint16(r)
			if r >= 'a' && r <= 'z' {
				code = uint16(strings.ToUpper(part)[0])
			}
			ok = true
		}
		if !ok {
			return desktopKeyCombo{}, fmt.Errorf("unknown key %q in combo %q", part, combo)
		}
		if i == len(parts)-1 {
			if isDesktopModifier(code) {
				return desktopKeyCombo{}, fmt.Errorf("key combo %q ends with a modifier", combo)
			}
			out.Key = code
			continue
		}
		if !isDesktopModifier(code) {
			return desktopKeyCombo{}, fmt.Errorf("%q is not a modifier in combo %q", part, combo)
		}
		out.Modifiers = append(out.Modifiers, code)
	}
	if out.Key == 0 {
		return desktopKeyCombo{}, fmt.Errorf("key combo %q has no main key", combo)
	}
	return out, nil
}

func isDesktopModifier(code uint16) bool {
	switch code {
	case 0x11, 0x10, 0x12, 0x5B:
		return true
	}
	return false
}
