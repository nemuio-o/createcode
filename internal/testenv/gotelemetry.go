package testenv

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

var modeFile = filepath.Join("go", "telemetry", "mode")

var learned struct {
	once sync.Once
	data []byte
	err  error
}

func DisableGoTelemetry(t testing.TB) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		return
	}
	learned.once.Do(learnOffMode)
	if learned.err != nil {
		t.Fatalf("disable Go telemetry: %v", learned.err)
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return
	}
	if !insideTempDir(dir) {

		return
	}
	path := filepath.Join(dir, modeFile)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("disable Go telemetry: %v", err)
	}
	if err := os.WriteFile(path, learned.data, 0o644); err != nil {
		t.Fatalf("disable Go telemetry: %v", err)
	}
}

func insideTempDir(dir string) bool {
	tmp := resolve(os.TempDir())
	dir = resolve(dir)
	rel, err := filepath.Rel(tmp, dir)
	if err != nil {
		return false
	}
	if runtime.GOOS == "windows" {

		if r, err := filepath.Rel(strings.ToLower(tmp), strings.ToLower(dir)); err == nil {
			rel = r
		}
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func resolve(path string) string {
	path = filepath.Clean(path)
	rest := ""
	for {
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			return filepath.Join(resolved, rest)
		}
		parent := filepath.Dir(path)
		if parent == path {
			return filepath.Join(path, rest)
		}
		rest = filepath.Join(filepath.Base(path), rest)
		path = parent
	}
}

func learnOffMode() {
	scratch, err := os.MkdirTemp("", "createcode-gotelemetry-")
	if err != nil {
		learned.err = err
		return
	}
	defer os.RemoveAll(scratch)
	configDir := scratch
	if runtime.GOOS == "darwin" || runtime.GOOS == "ios" {
		configDir = filepath.Join(scratch, "Library", "Application Support")
	}
	cmd := exec.Command("go", "telemetry", "off")
	cmd.Env = append(os.Environ(),
		"HOME="+scratch,
		"USERPROFILE="+scratch,
		"APPDATA="+scratch,
		"XDG_CONFIG_HOME="+scratch,
		"home="+scratch,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		learned.err = fmt.Errorf("go telemetry off: %v\n%s", err, out)
		return
	}
	data, err := os.ReadFile(filepath.Join(configDir, modeFile))
	if err != nil {
		learned.err = fmt.Errorf("read the mode file go telemetry off wrote: %w", err)
		return
	}
	learned.data = data
}
