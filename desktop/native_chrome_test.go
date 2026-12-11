package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestWindowOptionsPerOS(t *testing.T) {
	menu := application.NewMenu()

	win := windowOptionsFor("windows", application.WebviewGpuPolicyOnDemand, nil)
	if !win.Frameless || win.BackgroundType != application.BackgroundTypeTranslucent || win.Windows.BackdropType != application.Mica {
		t.Fatalf("windows: want frameless + translucent + Mica, got frameless=%v bg=%v backdrop=%v", win.Frameless, win.BackgroundType, win.Windows.BackdropType)
	}

	mac := windowOptionsFor("darwin", application.WebviewGpuPolicyOnDemand, nil)
	if mac.Frameless {
		t.Fatal("darwin: the window must keep its system title bar so the real traffic lights are shown")
	}
	if tb := mac.Mac.TitleBar; !tb.AppearsTransparent || !tb.FullSizeContent || !tb.HideTitle {
		t.Fatalf("darwin: want a transparent full-size title bar, got %+v", tb)
	}

	linux := windowOptionsFor("linux", application.WebviewGpuPolicyNever, menu)
	if linux.Frameless {
		t.Fatal("linux: the native GTK4 header bar needs a framed window")
	}
	if linux.Linux.MenuStyle != application.LinuxMenuStylePrimaryMenu || linux.Linux.Menu != menu {
		t.Fatalf("linux: want the menu in the header bar primary menu, got style=%v menu=%p", linux.Linux.MenuStyle, linux.Linux.Menu)
	}
	if linux.Linux.WebviewGpuPolicy != application.WebviewGpuPolicyNever {
		t.Fatalf("linux: GPU policy not passed through, got %v", linux.Linux.WebviewGpuPolicy)
	}

	for _, goos := range []string{"windows", "darwin", "linux", "freebsd"} {
		o := windowOptionsFor(goos, application.WebviewGpuPolicyOnDemand, nil)
		if o.MinWidth != minWindowWidth || o.MinHeight != minWindowHeight || o.Title != "CreateCode" {
			t.Fatalf("%s: shared window size/title changed: %+v", goos, o)
		}
	}
}

func TestResolveGPUPolicy(t *testing.T) {
	cases := []struct {
		name             string
		flag, env, saved string
		nvidia           bool
		want             application.WebviewGpuPolicy
		source           string
		wantErr          bool
	}{
		{name: "auto default", want: application.WebviewGpuPolicyOnDemand, source: "auto"},
		{name: "auto nvidia", nvidia: true, want: application.WebviewGpuPolicyNever, source: "auto"},
		{name: "saved beats auto", saved: "always", nvidia: true, want: application.WebviewGpuPolicyAlways, source: "saved"},
		{name: "env beats saved", env: "never", saved: "always", want: application.WebviewGpuPolicyNever, source: "env"},
		{name: "flag beats env", flag: "on-demand", env: "never", want: application.WebviewGpuPolicyOnDemand, source: "flag"},
		{name: "flag auto falls through", flag: "auto", env: "never", want: application.WebviewGpuPolicyNever, source: "env"},
		{name: "bad env ignored", env: "fast", nvidia: true, want: application.WebviewGpuPolicyNever, source: "auto"},
		{name: "bad saved ignored", saved: "???", want: application.WebviewGpuPolicyOnDemand, source: "auto"},
		{name: "bad flag fails", flag: "fast", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveGPUPolicy(tc.flag, tc.env, tc.saved, tc.nvidia)
			if tc.wantErr {
				if err == nil {
					t.Fatal("want an error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.Policy != tc.want || got.Source != tc.source {
				t.Fatalf("got %v/%s, want %v/%s", got.Policy, got.Source, tc.want, tc.source)
			}
		})
	}
}

func TestNvidiaDetection(t *testing.T) {
	missing := func(string) (os.FileInfo, error) { return nil, os.ErrNotExist }
	present := func(string) (os.FileInfo, error) { return nil, nil }
	if nvidiaDriverLoaded(missing) || !nvidiaDriverLoaded(present) {
		t.Fatal("nvidia detection should follow /proc/driver/nvidia/version")
	}
}

func TestDesktopPrefsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "CreateCode", "desktop-prefs.json")
	if got := loadDesktopPrefs(path); got.WebviewGPU != "" {
		t.Fatalf("missing file should load empty, got %+v", got)
	}
	if err := saveDesktopPrefs(path, desktopPrefs{WebviewGPU: gpuNever}); err != nil {
		t.Fatal(err)
	}
	if got := loadDesktopPrefs(path); got.WebviewGPU != gpuNever {
		t.Fatalf("round trip lost the value: %+v", got)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadDesktopPrefs(path); got.WebviewGPU != "" {
		t.Fatalf("corrupt file should load empty, got %+v", got)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".tmp" {
			t.Fatalf("temporary file left behind: %s", e.Name())
		}
	}
}

func TestBuildAppMenuPerOS(t *testing.T) {
	if buildAppMenu("windows", menuHandlers{}) != nil {
		t.Fatal("windows has no native menu; the frameless title bar carries the commands")
	}
	var emitted []string
	h := menuHandlers{emit: func(a string) { emitted = append(emitted, a) }}

	mac := buildMacMenu(h, false)
	if mac == nil {
		t.Fatal("darwin needs a global menu bar")
	}
	if mac.FindByRole(application.Quit) != nil {
		t.Fatal("darwin: Quit must be our item (active-Run check), not the Quit role")
	}
	for _, label := range []string{"Settings…", "Quit CreateCode", "New Session", "Open Quickly…", "Close Window", "Find in Session", "Zoom In", "Zoom Out", "Actual Size"} {
		if mac.FindByLabel(label) == nil {
			t.Fatalf("darwin: missing %q", label)
		}
	}

	gpu := &gpuToggle{choice: gpuChoice{Policy: application.WebviewGpuPolicyOnDemand, Source: "auto"}, invoke: func(fn func()) { fn() }}
	h.gpu = gpu
	linux := buildAppMenu("linux", h)
	if linux == nil || linux.FindByLabel(gpuLabelOn) == nil {
		t.Fatal("linux: the primary menu needs the hardware acceleration switch")
	}
	if !gpu.item.Checked() {
		t.Fatal("linux: acceleration on demand should show as checked")
	}
	if linux.FindByLabel("New Session") == nil || linux.FindByLabel("Quit") == nil {
		t.Fatal("linux: missing primary menu commands")
	}
}

func TestGPUToggleRunsMenuUpdateThroughInvoker(t *testing.T) {
	var saved desktopPrefs
	invoked := 0
	g := &gpuToggle{
		choice:    gpuChoice{Policy: application.WebviewGpuPolicyOnDemand, Source: "auto"},
		prefsPath: "prefs.json",
		save:      func(_ string, p desktopPrefs) error { saved = p; return nil },
		invoke:    func(fn func()) { invoked++; fn() },
	}
	g.attach(application.NewMenu())

	g.toggled(false)
	if saved.WebviewGPU != gpuNever {
		t.Fatalf("turning acceleration off should save never, got %q", saved.WebviewGPU)
	}
	if invoked != 1 {
		t.Fatalf("menu update must go through the main-thread invoker, calls=%d", invoked)
	}
	if g.item.Label() != gpuLabelRestart {
		t.Fatalf("label should say the change applies after restart, got %q", g.item.Label())
	}

	g.toggled(true)
	if saved.WebviewGPU != gpuOnDemand || g.item.Label() != gpuLabelOn || invoked != 2 {
		t.Fatalf("switching back: saved=%q label=%q invoked=%d", saved.WebviewGPU, g.item.Label(), invoked)
	}

	g.save = func(string, desktopPrefs) error { return errors.New("disk full") }
	g.toggled(false) // a save failure is logged, the menu still updates
	if invoked != 3 {
		t.Fatalf("menu should update even when saving fails, calls=%d", invoked)
	}
}

func TestGPUToggleLockedWhenSetAtLaunch(t *testing.T) {
	g := &gpuToggle{choice: gpuChoice{Policy: application.WebviewGpuPolicyNever, Source: "env"}}
	menu := application.NewMenu()
	g.attach(menu)
	if menu.FindByLabel(gpuLabelOverride) == nil || g.item.Enabled() {
		t.Fatal("a policy set by flag or environment should show as locked")
	}
}
