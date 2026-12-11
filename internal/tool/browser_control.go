package tool

// browser_control drives a real Chrome/Edge over the DevTools protocol. It is
// separate from the read-only `browser` tool: it can navigate, click and type,
// so every call needs approval. It uses one dedicated profile under
// ~/.createcode/browser-profile and a debug port bound to 127.0.0.1 only.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nemuio-o/createcode/internal/browser"
)

// browserControlDebugHost is the only address the debug port may bind to.
const browserControlDebugHost = "127.0.0.1"

const browserControlMaxText = 20000

// BrowserControlTool drives a browser over CDP.
type BrowserControlTool struct{ WS *Workspace }

func (BrowserControlTool) Name() string { return "browser_control" }
func (BrowserControlTool) Description() string {
	return "Drive a real Chrome/Edge over the DevTools protocol: action=navigate (http/https url), click (CSS selector), type (CSS selector + text), read (visible text, or a selector), screenshot (workspace-relative PNG), close. Uses a dedicated profile at ~/.createcode/browser-profile and a debug port bound to 127.0.0.1 only. Needs approval."
}
func (BrowserControlTool) RequiresApproval() bool { return true }
func (BrowserControlTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{
"action":{"type":"string","enum":["navigate","click","type","read","screenshot","close"]},
"url":{"type":"string","description":"http or https URL for navigate"},
"selector":{"type":"string","description":"CSS selector for click, type, or read"},
"text":{"type":"string","description":"text to type"},
"output":{"type":"string","description":"workspace-relative PNG path for screenshot (default browser-control.png)"}
},"required":["action"]}`)
}

// browserControlProfileDir is the dedicated profile directory.
func browserControlProfileDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return "", errors.New("cannot locate the home folder for the browser profile")
	}
	return filepathJoin(home, ".createcode", "browser-profile"), nil
}

// filepathJoin is filepath.Join, kept as a variable-free helper to make the
// profile path easy to assert in tests.
func filepathJoin(parts ...string) string {
	out := ""
	for _, p := range parts {
		if p == "" {
			continue
		}
		if out == "" {
			out = p
		} else {
			out = strings.TrimRight(out, `\/`) + string(os.PathSeparator) + strings.TrimLeft(p, `\/`)
		}
	}
	return out
}

// browserControlArgs builds the launch command. The debug address is pinned to
// loopback and the profile is explicit, so no stray browser instance shares the
// profile or listens on a public interface.
func browserControlArgs(port int, profile string) []string {
	return []string{
		"--headless=new",
		"--disable-gpu",
		"--no-first-run",
		"--no-default-browser-check",
		"--hide-scrollbars",
		"--mute-audio",
		"--disable-extensions",
		"--remote-debugging-address=" + browserControlDebugHost,
		"--remote-debugging-port=" + strconv.Itoa(port),
		"--user-data-dir=" + profile,
		"about:blank",
	}
}

func (t BrowserControlTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Action   string `json:"action"`
		URL      string `json:"url"`
		Selector string `json:"selector"`
		Text     string `json:"text"`
		Output   string `json:"output"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return Result{}, err
		}
	}
	action := strings.ToLower(strings.TrimSpace(a.Action))
	if action == "" {
		return Result{}, errors.New("action is required")
	}
	profile, err := browserControlProfileDir()
	if err != nil {
		return Result{}, err
	}
	if action == "close" {
		closeBrowserControl(profile)
		return Result{Title: "browser_control close", Output: "closed the browser control session"}, nil
	}
	if action == "navigate" {
		if err := validateURL(a.URL); err != nil {
			return Result{}, err
		}
	}
	sess, err := browserControlSessionFor(ctx, profile)
	if err != nil {
		return Result{}, err
	}
	switch action {
	case "navigate":
		if err := sess.page.navigate(ctx, strings.TrimSpace(a.URL)); err != nil {
			return Result{}, err
		}
		u, title, _ := sess.page.summary(ctx)
		out := "opened " + u
		if title != "" {
			out += " — " + title
		}
		return Result{Title: "browser_control navigate", Output: out}, nil
	case "click":
		if strings.TrimSpace(a.Selector) == "" {
			return Result{}, errors.New("click needs selector (a CSS selector)")
		}
		info, err := sess.page.click(ctx, a.Selector)
		if err != nil {
			return Result{}, err
		}
		out := "clicked " + strings.TrimSpace(a.Selector)
		if info.Text != "" {
			out += " (" + info.Text + ")"
		}
		return Result{Title: "browser_control click", Output: out}, nil
	case "type":
		if strings.TrimSpace(a.Selector) == "" {
			return Result{}, errors.New("type needs selector (a CSS selector)")
		}
		if a.Text == "" {
			return Result{}, errors.New("type needs text")
		}
		if _, err := sess.page.typeText(ctx, a.Selector, a.Text); err != nil {
			return Result{}, err
		}
		return Result{Title: "browser_control type", Output: fmt.Sprintf("typed %d characters into %s", len([]rune(a.Text)), a.Selector)}, nil
	case "read":
		text, err := sess.page.readText(ctx, a.Selector, browserControlMaxText)
		if err != nil {
			return Result{}, err
		}
		if text == "" {
			text = "(no text)"
		}
		return Result{Title: "browser_control read", Output: text}, nil
	case "screenshot":
		return t.screenshot(ctx, sess, a.Output)
	default:
		return Result{}, fmt.Errorf("unknown action %q (want navigate, click, type, read, screenshot, or close)", a.Action)
	}
}

func (t BrowserControlTool) screenshot(ctx context.Context, sess *browserControlSession, output string) (Result, error) {
	if t.WS == nil {
		return Result{}, errors.New("browser_control screenshot needs a workspace")
	}
	rel := strings.TrimSpace(output)
	if rel == "" {
		rel = "browser-control.png"
	}
	abs, err := t.WS.Resolve(rel)
	if err != nil {
		return Result{}, err
	}
	if err := t.WS.checkDenied(abs); err != nil {
		return Result{}, err
	}
	if err := os.MkdirAll(filepathDir(abs), 0o755); err != nil {
		return Result{}, err
	}
	t.WS.recordBefore(abs)
	if err := sess.page.screenshot(ctx, abs); err != nil {
		return Result{}, err
	}
	t.WS.recordAfterOp(abs, "write")
	return Result{Title: "browser_control screenshot", Output: "wrote " + rel}, nil
}

func filepathDir(path string) string {
	if i := strings.LastIndexAny(path, `\/`); i > 0 {
		return path[:i]
	}
	return "."
}

// --- session lifecycle --------------------------------------------------

type browserControlSession struct {
	profile   string
	cmd       *exec.Cmd
	browserWS string
	page      *cdpPage
}

var (
	bcSessionsMu sync.Mutex
	bcSessions   = map[string]*browserControlSession{}
)

func browserControlSessionFor(ctx context.Context, profile string) (*browserControlSession, error) {
	bcSessionsMu.Lock()
	defer bcSessionsMu.Unlock()
	if s := bcSessions[profile]; s != nil {
		return s, nil
	}
	s, err := startBrowserControl(ctx, profile)
	if err != nil {
		return nil, err
	}
	bcSessions[profile] = s
	return s, nil
}

func closeBrowserControl(profile string) {
	bcSessionsMu.Lock()
	s := bcSessions[profile]
	delete(bcSessions, profile)
	bcSessionsMu.Unlock()
	if s != nil {
		s.Close()
	}
}

func freeLoopbackPort() (int, error) {
	l, err := net.Listen("tcp", net.JoinHostPort(browserControlDebugHost, "0"))
	if err != nil {
		return 0, err
	}
	defer l.Close()
	addr, ok := l.Addr().(*net.TCPAddr)
	if !ok {
		return 0, errors.New("could not allocate a loopback debug port")
	}
	return addr.Port, nil
}

func startBrowserControl(ctx context.Context, profile string) (*browserControlSession, error) {
	exe, err := browser.Find()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(profile, 0o700); err != nil {
		return nil, fmt.Errorf("create browser profile: %w", err)
	}
	port, err := freeLoopbackPort()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(exe, browserControlArgs(port, profile)...)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start browser: %w", err)
	}
	fail := func(err error) (*browserControlSession, error) {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		return nil, err
	}
	wsURL, err := waitDevToolsURL(ctx, stderr, 20*time.Second)
	if err != nil {
		return fail(err)
	}
	pageWS, err := findPageTarget(ctx, wsURL)
	if err != nil {
		return fail(err)
	}
	ws, err := wsDial(ctx, pageWS)
	if err != nil {
		return fail(fmt.Errorf("connect to browser: %w", err))
	}
	page := &cdpPage{loadedCh: make(chan struct{})}
	page.s = newCDPSession(ws, page.handle)
	for _, method := range []string{"Page.enable", "Runtime.enable"} {
		if err := page.s.call(ctx, method, nil, nil); err != nil {
			_ = ws.Close()
			return fail(err)
		}
	}
	return &browserControlSession{profile: profile, cmd: cmd, browserWS: wsURL, page: page}, nil
}

// Close asks the browser to shut down and reaps the process.
func (s *browserControlSession) Close() {
	_ = s.page.s.ws.Close()
	closeBrowser(s.browserWS)
	done := make(chan struct{})
	go func() {
		_ = s.cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		_ = s.cmd.Process.Kill()
		<-done
	}
}

// waitDevToolsURL reads the browser's stderr until it prints its DevTools
// WebSocket address.
func waitDevToolsURL(ctx context.Context, stderr io.Reader, timeout time.Duration) (string, error) {
	found := make(chan string, 1)
	var tail strings.Builder
	var tmu sync.Mutex
	go func() {
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		sent := false
		for sc.Scan() {
			line := sc.Text()
			if !sent {
				if i := strings.Index(line, "DevTools listening on "); i >= 0 {
					found <- strings.TrimSpace(line[i+len("DevTools listening on "):])
					sent = true
					continue
				}
				tmu.Lock()
				if tail.Len() < 4096 {
					tail.WriteString(line + "\n")
				}
				tmu.Unlock()
			}
		}
		if !sent {
			close(found)
		}
	}()
	select {
	case u, ok := <-found:
		if !ok || u == "" {
			tmu.Lock()
			defer tmu.Unlock()
			return "", fmt.Errorf("browser exited before DevTools started: %s", strings.TrimSpace(tail.String()))
		}
		return u, nil
	case <-time.After(timeout):
		return "", errors.New("browser did not start DevTools in time")
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// findPageTarget returns the WebSocket URL of the browser's first page.
func findPageTarget(ctx context.Context, browserWS string) (string, error) {
	u, err := url.Parse(browserWS)
	if err != nil {
		return "", err
	}
	host := u.Host
	if h, _, err := net.SplitHostPort(host); err == nil && (h == "0.0.0.0" || h == "::") {
		// The debug socket is loopback-only; normalize a wildcard host.
		_, port, _ := net.SplitHostPort(host)
		host = net.JoinHostPort(browserControlDebugHost, port)
	}
	list := "http://" + host + "/json/list"
	c := &http.Client{Timeout: 5 * time.Second}
	for i := 0; i < 20; i++ {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, list, nil)
		resp, err := c.Do(req)
		if err == nil {
			var targets []struct {
				Type string `json:"type"`
				WS   string `json:"webSocketDebuggerUrl"`
			}
			derr := json.NewDecoder(resp.Body).Decode(&targets)
			resp.Body.Close()
			if derr == nil {
				for _, t := range targets {
					if t.Type == "page" && t.WS != "" {
						return t.WS, nil
					}
				}
			}
		}
		sleepCtx(ctx, 150*time.Millisecond)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
	}
	return "", errors.New("browser has no page to drive")
}

// closeBrowser asks the browser to shut down over its DevTools socket.
func closeBrowser(browserWS string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, err := wsDial(ctx, browserWS)
	if err != nil {
		return
	}
	defer ws.Close()
	msg, err := json.Marshal(map[string]any{"id": 1, "method": "Browser.close"})
	if err != nil {
		return
	}
	_ = ws.writeFrame(0x1, msg)
}
