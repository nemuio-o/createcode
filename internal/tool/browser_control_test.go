package tool

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/testenv"
)

func TestBrowserControlURLValidation(t *testing.T) {
	for _, ok := range []string{"http://example.com", "https://example.com/a?b=c"} {
		if err := validateURL(ok); err != nil {
			t.Errorf("%q should be allowed: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "ftp://example.com", "file:///etc/passwd", "javascript:alert(1)"} {
		if err := validateURL(bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
}

func TestBrowserControlRejectsBadURLBeforeLaunch(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	testenv.DisableGoTelemetry(t)
	tool := BrowserControlTool{WS: mustWS(t)}
	if _, err := tool.Run(context.Background(), mustJSON(t, map[string]any{"action": "navigate", "url": "ftp://x"})); err == nil {
		t.Fatal("a non-http URL must be refused")
	}
}

func TestBrowserControlArgsAreLoopbackOnly(t *testing.T) {
	profile := filepath.Join("home", ".createcode", "browser-profile")
	args := browserControlArgs(12345, profile)
	joined := strings.Join(args, "\n")
	if !strings.Contains(joined, "--remote-debugging-address=127.0.0.1") {
		t.Fatalf("debug address must be loopback: %v", args)
	}
	if !strings.Contains(joined, "--remote-debugging-port=12345") {
		t.Fatalf("debug port missing: %v", args)
	}
	if !strings.Contains(joined, "--user-data-dir="+profile) {
		t.Fatalf("profile missing: %v", args)
	}
	for _, a := range args {
		if strings.Contains(a, "--remote-debugging-address=") && a != "--remote-debugging-address=127.0.0.1" {
			t.Fatalf("debug address must be exactly loopback: %q", a)
		}
	}
}

func TestBrowserControlProfileDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	testenv.DisableGoTelemetry(t)
	dir, err := browserControlProfileDir()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, ".createcode", "browser-profile")
	if dir != want {
		t.Fatalf("profile dir = %q, want %q", dir, want)
	}
}

func TestBrowserControlRequiresApproval(t *testing.T) {
	if !(BrowserControlTool{}).RequiresApproval() {
		t.Fatal("browser_control must require approval")
	}
}

func TestBrowserControlCloseWithoutSession(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	testenv.DisableGoTelemetry(t)
	tool := BrowserControlTool{WS: mustWS(t)}
	if _, err := tool.Run(context.Background(), mustJSON(t, map[string]any{"action": "close"})); err != nil {
		t.Fatalf("close without a session should be a no-op: %v", err)
	}
}
