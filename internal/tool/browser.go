package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/nemuio-o/createcode/internal/browser"
)

// BrowserTool renders a URL in a headless browser: dump the DOM or save a PNG
// screenshot inside the workspace.
type BrowserTool struct{ WS *Workspace }

func (BrowserTool) Name() string { return "browser" }
func (BrowserTool) Description() string {
	return "Render a URL in a headless browser: {action: dom|screenshot|compare|console|assert, url, output}. screenshot writes a PNG (workspace-relative, default browser.png). compare diffs the rendered page against a reference PNG (reference, tolerance, optional output diff PNG). console reports console messages and uncaught errors. assert checks the DOM contains/notContains text."
}
func (BrowserTool) RequiresApproval() bool { return true }
func (BrowserTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"action":{"type":"string"},"url":{"type":"string"},"output":{"type":"string"},"reference":{"type":"string"},"tolerance":{"type":"integer"},"contains":{"type":"array","items":{"type":"string"}},"notContains":{"type":"array","items":{"type":"string"}}},"required":["url"]}`)
}

func (t BrowserTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Action      string   `json:"action"`
		URL         string   `json:"url"`
		Output      string   `json:"output"`
		Reference   string   `json:"reference"`
		Tolerance   int      `json:"tolerance"`
		Contains    []string `json:"contains"`
		NotContains []string `json:"notContains"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return Result{}, err
		}
	}
	if err := validateURL(a.URL); err != nil {
		return Result{}, err
	}
	action := strings.ToLower(strings.TrimSpace(a.Action))
	if action == "" {
		action = "dom"
	}
	switch action {
	case "dom":
		dom, err := browser.DOM(ctx, a.URL, browser.Options{})
		if err != nil {
			return Result{}, err
		}
		return Result{Title: "browser dom", Output: dom}, nil
	case "screenshot":
		rel := strings.TrimSpace(a.Output)
		if rel == "" {
			rel = "browser.png"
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
		if err := browser.Screenshot(ctx, a.URL, abs, browser.Options{}); err != nil {
			return Result{}, err
		}
		t.WS.recordAfterOp(abs, "write")
		return Result{Title: "browser screenshot", Output: "wrote " + filepath.ToSlash(rel)}, nil
	case "compare":
		return t.compare(ctx, a.URL, a.Reference, a.Output, a.Tolerance)
	case "console":
		msgs, err := browser.Console(ctx, a.URL, browser.Options{})
		if err != nil {
			return Result{}, err
		}
		if len(msgs) == 0 {
			return Result{Title: "browser console", Output: "(no console messages)"}, nil
		}
		var lines []string
		for _, m := range msgs {
			tag := "log"
			if m.Uncaught {
				tag = "error"
			}
			line := fmt.Sprintf("[%s] %s", tag, m.Text)
			if m.Source != "" {
				line += " (" + m.Source + ")"
			}
			lines = append(lines, line)
		}
		return Result{Title: "browser console", Output: strings.Join(lines, "\n")}, nil
	case "assert":
		return t.assert(ctx, a.URL, a.Contains, a.NotContains)
	default:
		return Result{}, fmt.Errorf("unknown browser action %q (want dom, screenshot, compare, console, or assert)", a.Action)
	}
}

func (t BrowserTool) assert(ctx context.Context, url string, contains, notContains []string) (Result, error) {
	if len(contains) == 0 && len(notContains) == 0 {
		return Result{}, fmt.Errorf("assert requires contains or notContains")
	}
	dom, err := browser.DOM(ctx, url, browser.Options{})
	if err != nil {
		return Result{}, err
	}
	checks := make([]browser.Check, 0, len(contains)+len(notContains))
	for _, c := range contains {
		checks = append(checks, browser.Check{Contains: c})
	}
	for _, c := range notContains {
		checks = append(checks, browser.Check{NotContains: c})
	}
	res := browser.AssertDOM(dom, checks)
	if res.Passed {
		return Result{Title: "browser assert", Output: fmt.Sprintf("PASS: %d check(s) on %s", len(res.Assertions), url)}, nil
	}
	return Result{
		Title:   "browser assert",
		Output:  "FAIL: " + strings.Join(res.Failures, "; "),
		IsError: true,
	}, nil
}

func (t BrowserTool) compare(ctx context.Context, url, reference, output string, tolerance int) (Result, error) {
	refRel := strings.TrimSpace(reference)
	if refRel == "" {
		return Result{}, fmt.Errorf("reference is required for compare")
	}
	refAbs, err := t.WS.Resolve(refRel)
	if err != nil {
		return Result{}, err
	}
	if tolerance < 0 || tolerance > 255 {
		return Result{}, fmt.Errorf("tolerance must be 0-255, got %d", tolerance)
	}
	dir, err := os.MkdirTemp("", "cc-compare-")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(dir)
	shot := filepath.Join(dir, "shot.png")
	if err := browser.Screenshot(ctx, url, shot, browser.Options{}); err != nil {
		return Result{}, err
	}
	res, diff, err := browser.Compare(shot, refAbs, uint8(tolerance))
	if err != nil {
		return Result{}, err
	}
	msg := fmt.Sprintf("compared %s vs %s: %d/%d pixels differ (%.2f%%)", url, filepath.ToSlash(refRel), res.Differing, res.Total, res.Ratio*100)
	if outRel := strings.TrimSpace(output); outRel != "" {
		abs, err := t.WS.Resolve(outRel)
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
		if err := os.WriteFile(abs, diff, 0o644); err != nil {
			return Result{}, err
		}
		t.WS.recordAfterOp(abs, "write")
		msg += " -> " + filepath.ToSlash(outRel)
	}
	return Result{Title: "browser compare", Output: msg}, nil
}

func validateURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fmt.Errorf("url is required")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("url scheme must be http or https, got %q", u.Scheme)
	}
	if u.Host == "" {
		return fmt.Errorf("url has no host: %s", raw)
	}
	return nil
}
