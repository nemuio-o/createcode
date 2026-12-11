package tool

import (
	"context"
	"strings"
	"testing"
)

// fakeDesktop records what the tool asked the "OS" to do.
type fakeDesktop struct {
	windows  []desktopWindow
	fg       desktopWindow
	at       desktopWindow
	clicked  bool
	typed    string
	keySent  string
	focused  string
	shotCall bool
}

func (f *fakeDesktop) Windows(context.Context) ([]desktopWindow, error) { return f.windows, nil }
func (f *fakeDesktop) Foreground(context.Context) (desktopWindow, error) {
	return f.fg, nil
}
func (f *fakeDesktop) WindowAt(context.Context, int, int) (desktopWindow, error) { return f.at, nil }
func (f *fakeDesktop) Focus(ctx context.Context, title string) (desktopWindow, error) {
	f.focused = title
	return f.fg, nil
}
func (f *fakeDesktop) Click(context.Context, int, int) error {
	f.clicked = true
	return nil
}
func (f *fakeDesktop) TypeText(_ context.Context, text string) error {
	f.typed = text
	return nil
}
func (f *fakeDesktop) Key(_ context.Context, combo string) error {
	f.keySent = combo
	return nil
}
func (f *fakeDesktop) Screenshot(_ context.Context, path, window string) (string, error) {
	f.shotCall = true
	return window, nil
}

func TestDesktopDisabledByDefault(t *testing.T) {
	tool := DesktopTool{Backend: &fakeDesktop{}, AllowedApps: []string{"notepad"}}
	_, err := tool.Run(context.Background(), mustJSON(t, map[string]any{"action": "windows"}))
	if err == nil || !strings.Contains(err.Error(), "off") {
		t.Fatalf("err = %v, want disabled error", err)
	}
}

func TestDesktopRefusesAppsOutsideAllowlist(t *testing.T) {
	fake := &fakeDesktop{
		windows: []desktopWindow{{Title: "Calculator", Process: "calc.exe"}},
		fg:      desktopWindow{Title: "Calculator", Process: "calc.exe"},
		at:      desktopWindow{Title: "Calculator", Process: "calc.exe"},
	}
	tool := DesktopTool{Enabled: true, AllowedApps: []string{"notepad"}, Backend: fake}

	if _, err := tool.Run(context.Background(), mustJSON(t, map[string]any{"action": "focus", "window": "Calculator"})); err == nil {
		t.Fatal("focusing a non-allowed app should be refused")
	}
	if _, err := tool.Run(context.Background(), mustJSON(t, map[string]any{"action": "type", "text": "hi"})); err == nil {
		t.Fatal("typing into a non-allowed app should be refused")
	}
	if _, err := tool.Run(context.Background(), mustJSON(t, map[string]any{"action": "key", "key": "enter"})); err == nil {
		t.Fatal("sending a key to a non-allowed app should be refused")
	}
	if _, err := tool.Run(context.Background(), mustJSON(t, map[string]any{"action": "click", "x": 10, "y": 10})); err == nil {
		t.Fatal("clicking in a non-allowed app should be refused")
	}
	if fake.clicked || fake.typed != "" || fake.keySent != "" || fake.focused != "" {
		t.Fatalf("no input may be sent to a refused app: %+v", fake)
	}
}

func TestDesktopAllowsListedApp(t *testing.T) {
	fake := &fakeDesktop{
		windows: []desktopWindow{{Title: "Untitled - Notepad", Process: "notepad.exe"}},
		fg:      desktopWindow{Title: "Untitled - Notepad", Process: "notepad.exe"},
	}
	tool := DesktopTool{Enabled: true, AllowedApps: []string{"Notepad"}, Backend: fake}

	if _, err := tool.Run(context.Background(), mustJSON(t, map[string]any{"action": "focus", "window": "Notepad"})); err != nil {
		t.Fatalf("focus allowed app: %v", err)
	}
	if _, err := tool.Run(context.Background(), mustJSON(t, map[string]any{"action": "type", "text": "hello"})); err != nil {
		t.Fatalf("type into allowed app: %v", err)
	}
	if fake.typed != "hello" {
		t.Fatalf("typed = %q", fake.typed)
	}
}

func TestDesktopWindowsListHidesDisallowed(t *testing.T) {
	fake := &fakeDesktop{windows: []desktopWindow{
		{Title: "Notepad", Process: "notepad.exe"},
		{Title: "Secret", Process: "vault.exe"},
	}}
	tool := DesktopTool{Enabled: true, AllowedApps: []string{"notepad"}, Backend: fake}
	r, err := tool.Run(context.Background(), mustJSON(t, map[string]any{"action": "windows"}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.Output, "Secret") || strings.Contains(r.Output, "vault") {
		t.Fatalf("disallowed window leaked: %q", r.Output)
	}
	if !strings.Contains(r.Output, "Notepad") {
		t.Fatalf("allowed window missing: %q", r.Output)
	}
}

func TestDesktopRequiresApproval(t *testing.T) {
	if !(DesktopTool{}).RequiresApproval() {
		t.Fatal("desktop must require approval")
	}
}

func TestParseDesktopCombo(t *testing.T) {
	c, err := parseDesktopCombo("ctrl+shift+s")
	if err != nil {
		t.Fatal(err)
	}
	if c.Key != 0x53 || len(c.Modifiers) != 2 {
		t.Fatalf("combo = %+v", c)
	}
	if _, err := parseDesktopCombo("ctrl+"); err == nil {
		t.Fatal("trailing modifier should be refused")
	}
	if _, err := parseDesktopCombo("hyper+x"); err == nil {
		t.Fatal("unknown key should be refused")
	}
}
