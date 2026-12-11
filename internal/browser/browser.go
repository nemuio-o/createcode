// Package browser drives an installed headless browser (Chrome/Chromium/Edge)
// to render a URL: capture the serialized DOM or a PNG screenshot.
package browser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// DefaultWait is how long a render waits for scripts before capturing.
const DefaultWait = 2 * time.Second

// Options controls a render.
type Options struct {
	Width  int
	Height int
	// Wait is the virtual time budget granted to page scripts.
	Wait time.Duration
}

// Find returns the path to a headless-capable browser. CREATECODE_BROWSER
// overrides detection.
func Find() (string, error) {
	if p := strings.TrimSpace(os.Getenv("CREATECODE_BROWSER")); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
		if lp, err := exec.LookPath(p); err == nil {
			return lp, nil
		}
		return "", fmt.Errorf("CREATECODE_BROWSER=%s not found", p)
	}
	for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "chrome", "msedge", "microsoft-edge"} {
		if lp, err := exec.LookPath(name); err == nil {
			return lp, nil
		}
	}
	for _, p := range platformPaths() {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", errors.New("no headless browser found (install Chrome/Chromium/Edge or set CREATECODE_BROWSER)")
}

func platformPaths() []string {
	switch runtime.GOOS {
	case "windows":
		var out []string
		for _, base := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LOCALAPPDATA")} {
			if base == "" {
				continue
			}
			out = append(out,
				filepath.Join(base, "Google", "Chrome", "Application", "chrome.exe"),
				filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe"),
			)
		}
		return out
	case "darwin":
		return []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		}
	default:
		return []string{
			"/usr/bin/google-chrome", "/usr/bin/chromium", "/usr/bin/chromium-browser", "/usr/bin/microsoft-edge",
		}
	}
}

func withDefaults(o Options) Options {
	if o.Width <= 0 {
		o.Width = 1280
	}
	if o.Height <= 0 {
		o.Height = 800
	}
	if o.Wait <= 0 {
		o.Wait = DefaultWait
	}
	return o
}

func baseArgs(o Options, userDataDir string) []string {
	return []string{
		"--headless=new",
		"--disable-gpu",
		"--no-sandbox",
		"--no-first-run",
		"--no-default-browser-check",
		"--hide-scrollbars",
		"--user-data-dir=" + userDataDir,
		"--window-size=" + strconv.Itoa(o.Width) + "," + strconv.Itoa(o.Height),
		"--virtual-time-budget=" + strconv.FormatInt(o.Wait.Milliseconds(), 10),
	}
}

// DOM renders url and returns the serialized DOM.
func DOM(ctx context.Context, url string, opts Options) (string, error) {
	exe, err := Find()
	if err != nil {
		return "", err
	}
	opts = withDefaults(opts)
	dir, err := os.MkdirTemp("", "cc-browser-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	args := append(baseArgs(opts, dir), "--dump-dom", url)
	cmd := exec.CommandContext(ctx, exe, args...)
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			return "", fmt.Errorf("browser dump-dom failed: %w: %s", err, strings.TrimSpace(string(ee.Stderr)))
		}
		return "", fmt.Errorf("browser dump-dom failed: %w", err)
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

// Screenshot renders url and writes a PNG to outPath.
func Screenshot(ctx context.Context, url, outPath string, opts Options) error {
	exe, err := Find()
	if err != nil {
		return err
	}
	if strings.TrimSpace(outPath) == "" {
		return errors.New("screenshot output path is empty")
	}
	opts = withDefaults(opts)
	if abs, aerr := filepath.Abs(outPath); aerr == nil {
		outPath = abs
	}
	dir, err := os.MkdirTemp("", "cc-browser-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	args := append(baseArgs(opts, dir), "--screenshot="+outPath, url)
	cmd := exec.CommandContext(ctx, exe, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("browser screenshot failed: %w: %s", err, strings.TrimSpace(string(out)))
	}
	if _, err := os.Stat(outPath); err != nil {
		return fmt.Errorf("browser did not write %s: %w", outPath, err)
	}
	return nil
}
