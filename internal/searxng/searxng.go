// Package searxng runs a private SearXNG instance for the websearch tool in a
// container, so web search can be turned on with one confirmation.
package searxng

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// Image is the one the SearXNG project publishes.
	Image         = "docker.io/searxng/searxng:latest"
	containerName = "createcode-searxng"
	containerPort = "8080"

	setupTimeout = 15 * time.Minute
	readyTimeout = 2 * time.Minute
)

// Steps of a setup, in order.
const (
	StepDownload = "download"
	StepStart    = "start"
	StepVerify   = "verify"
)

// ErrBusy is returned when a setup or removal is already running.
var ErrBusy = errors.New("a web search setup is already running")

// ErrNoRuntime is returned when neither Docker nor Podman can be used.
var ErrNoRuntime = errors.New("Docker or Podman is not installed or not running")

// Runner executes the container CLI and returns its standard output.
type Runner func(ctx context.Context, name string, args ...string) (string, error)

// Status describes the managed instance.
type Status struct {
	// Runtime is "docker" or "podman", empty when neither is installed.
	Runtime string `json:"runtime"`
	// RuntimeReady is false when the runtime is installed but not running.
	RuntimeReady bool `json:"runtimeReady"`
	// Managed reports that the container CreateCode created exists.
	Managed bool `json:"managed"`
	// Running reports that this container is running.
	Running bool `json:"running"`
	// State is idle, working, or failed. It describes the last setup only.
	State string `json:"state"`
	Step  string `json:"step,omitempty"`
	Error string `json:"error,omitempty"`
}

// Manager serialises setup and removal. The zero value is not usable; use New.
type Manager struct {
	dir      string
	run      Runner
	lookPath func(string) (string, error)
	verify   func(ctx context.Context, baseURL string) error

	mu    sync.Mutex
	busy  bool
	state string
	step  string
	err   string
}

// New returns a manager that keeps the instance's settings file under dir.
func New(dir string) *Manager {
	return &Manager{dir: dir, run: runCommand, lookPath: exec.LookPath, verify: waitReady, state: "idle"}
}

func (m *Manager) runtime() string {
	for _, name := range []string{"docker", "podman"} {
		if _, err := m.lookPath(name); err == nil {
			return name
		}
	}
	return ""
}

// Status never changes anything. While a setup runs it does not call the runtime.
func (m *Manager) Status(ctx context.Context) Status {
	m.mu.Lock()
	out := Status{State: m.state, Step: m.step, Error: m.err}
	busy := m.busy
	m.mu.Unlock()
	out.Runtime = m.runtime()
	if out.Runtime == "" {
		return out
	}
	if busy {
		out.RuntimeReady = true
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if _, err := m.run(ctx, out.Runtime, "ps", "-q"); err != nil {
		return out
	}
	out.RuntimeReady = true
	if running, err := m.run(ctx, out.Runtime, "inspect", "-f", "{{.State.Running}}", containerName); err == nil {
		out.Managed = true
		out.Running = strings.TrimSpace(running) == "true"
	}
	return out
}

func (m *Manager) begin(step string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.busy {
		return ErrBusy
	}
	m.busy, m.state, m.step, m.err = true, "working", step, ""
	return nil
}

func (m *Manager) setStep(step string) {
	m.mu.Lock()
	m.step = step
	m.mu.Unlock()
}

func (m *Manager) finish(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.busy = false
	if err != nil {
		m.state, m.err = "failed", err.Error()
		return
	}
	m.state, m.step, m.err = "idle", "", ""
}

// Setup starts the instance in the background and calls save with its address
// once it answers. It returns before the download finishes; poll Status.
func (m *Manager) Setup(ctx context.Context, save func(baseURL string) error) error {
	if status := m.Status(ctx); !status.RuntimeReady {
		return ErrNoRuntime
	}
	if err := m.begin(StepDownload); err != nil {
		return err
	}
	// The setup outlives the request that asked for it.
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), setupTimeout)
	go func() {
		defer cancel()
		m.finish(m.setup(work, save))
	}()
	return nil
}

func (m *Manager) setup(ctx context.Context, save func(string) error) error {
	runtime := m.runtime()
	if _, err := m.run(ctx, runtime, "pull", Image); err != nil {
		return fmt.Errorf("SearXNG could not be downloaded: %w", err)
	}
	m.setStep(StepStart)
	if err := m.writeSettings(); err != nil {
		return err
	}
	port, err := freePort()
	if err != nil {
		return err
	}
	// Replaces only the container CreateCode created; other ones keep their name.
	_, _ = m.run(ctx, runtime, "rm", "-f", containerName)
	if _, err := m.run(ctx, runtime, "run", "-d", "--name", containerName, "--restart", "unless-stopped",
		"-p", "127.0.0.1:"+strconv.Itoa(port)+":"+containerPort, "-v", m.dir+":/etc/searxng", Image); err != nil {
		_, _ = m.run(ctx, runtime, "rm", "-f", containerName)
		return fmt.Errorf("SearXNG could not be started: %w", err)
	}
	m.setStep(StepVerify)
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	if err := m.verify(ctx, base); err != nil {
		_, _ = m.run(context.WithoutCancel(ctx), runtime, "rm", "-f", containerName)
		return fmt.Errorf("SearXNG started but did not answer a test search: %w", err)
	}
	if err := save(base); err != nil {
		return fmt.Errorf("SearXNG is running, but its address could not be saved: %w", err)
	}
	return nil
}

// Remove deletes the container CreateCode created and returns its address, empty
// when there was none, so the caller can clear a setting that points at it.
func (m *Manager) Remove(ctx context.Context) (string, error) {
	status := m.Status(ctx)
	if !status.RuntimeReady {
		return "", ErrNoRuntime
	}
	if err := m.begin(StepStart); err != nil {
		return "", err
	}
	defer m.finish(nil)
	port, err := m.run(ctx, status.Runtime, "inspect", "-f", `{{(index (index .HostConfig.PortBindings "`+containerPort+`/tcp") 0).HostPort}}`, containerName)
	if err != nil {
		return "", nil
	}
	if _, err := m.run(ctx, status.Runtime, "rm", "-f", containerName); err != nil {
		return "", fmt.Errorf("SearXNG could not be removed: %w", err)
	}
	return "http://127.0.0.1:" + strings.TrimSpace(port), nil
}

// writeSettings turns on JSON output, which the websearch tool reads and which
// the published image leaves off.
func (m *Manager) writeSettings() error {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return err
	}
	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		return fmt.Errorf("SearXNG settings could not be written: %w", err)
	}
	body := "use_default_settings: true\nserver:\n  secret_key: \"" + hex.EncodeToString(secret) + "\"\n  limiter: false\nsearch:\n  formats:\n    - html\n    - json\n"
	if err := os.WriteFile(filepath.Join(m.dir, "settings.yml"), []byte(body), 0o644); err != nil {
		return fmt.Errorf("SearXNG settings could not be written: %w", err)
	}
	return nil
}

func freePort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("no free local port: %w", err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port, nil
}

func waitReady(ctx context.Context, baseURL string) error {
	ctx, cancel := context.WithTimeout(ctx, readyTimeout)
	defer cancel()
	target := baseURL + "/search?" + url.Values{"q": {"createcode"}, "format": {"json"}}.Encode()
	client := &http.Client{Timeout: 20 * time.Second}
	var last error
	for {
		if last = testSearch(ctx, client, target); last == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return last
		case <-time.After(2 * time.Second):
		}
	}
}

func testSearch(ctx context.Context, client *http.Client, target string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("no answer")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var body struct {
		Results []json.RawMessage `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&body); err != nil || body.Results == nil {
		return errors.New("the answer was not SearXNG JSON")
	}
	return nil
}

func runCommand(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	hideWindow(cmd)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		lines := strings.Split(strings.TrimSpace(stderr.String()), "\n")
		if last := strings.TrimSpace(lines[len(lines)-1]); last != "" {
			if len(last) > 300 {
				last = last[:300]
			}
			return "", errors.New(last)
		}
		return "", err
	}
	return string(out), nil
}
