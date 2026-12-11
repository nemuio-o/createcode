package devserver

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Server describes a detected development server: how to start it and which
// port it is expected to listen on.
type Server struct {
	Manager string `json:"manager"`
	Command string `json:"command"`
	Script  string `json:"script"`
	Port    int    `json:"port"`
	Source  string `json:"source"`
}

// Detect inspects dir for a runnable development server and returns it. The
// bool is false when nothing recognizable is found. Detection is purely local:
// no network access and no process starts.
func Detect(dir string) (Server, bool) {
	if dir == "" {
		dir = "."
	}
	if s, ok := detectNode(dir); ok {
		return s, true
	}
	if s, ok := detectDjango(dir); ok {
		return s, true
	}
	return Server{}, false
}

func detectNode(dir string) (Server, bool) {
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return Server{}, false
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if err := json.Unmarshal(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), &pkg); err != nil {
		return Server{}, false
	}
	script := ""
	for _, name := range []string{"dev", "start", "serve", "develop"} {
		if _, ok := pkg.Scripts[name]; ok {
			script = name
			break
		}
	}
	if script == "" {
		return Server{}, false
	}
	manager := detectManager(dir)
	port := parsePort(pkg.Scripts[script])
	if port == 0 {
		port = envPort(dir)
	}
	return Server{
		Manager: manager,
		Command: manager + " run " + script,
		Script:  script,
		Port:    port,
		Source:  "package.json:" + script,
	}, true
}

// Manager returns the Node package manager for the project in dir (pnpm/yarn/
// bun/npm), based on lockfiles; "npm" when none is found.
func Manager(dir string) string { return detectManager(dir) }

func detectManager(dir string) string {
	for _, probe := range []struct{ file, manager string }{
		{"pnpm-lock.yaml", "pnpm"},
		{"yarn.lock", "yarn"},
		{"bun.lockb", "bun"},
		{"bun.lock", "bun"},
	} {
		if _, err := os.Stat(filepath.Join(dir, probe.file)); err == nil {
			return probe.manager
		}
	}
	return "npm"
}

func detectDjango(dir string) (Server, bool) {
	if _, err := os.Stat(filepath.Join(dir, "manage.py")); err != nil {
		return Server{}, false
	}
	return Server{
		Manager: "python",
		Command: "python manage.py runserver",
		Script:  "runserver",
		Port:    8000,
		Source:  "manage.py",
	}, true
}

var (
	portFlagRe = regexp.MustCompile(`(?:--port[= ]|-p )(\d{1,5})`)
	portEnvRe  = regexp.MustCompile(`\bPORT=(\d{1,5})`)
)

// parsePort extracts an explicit port from a script string, or 0 if none.
func parsePort(script string) int {
	if m := portFlagRe.FindStringSubmatch(script); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil && validPort(n) {
			return n
		}
	}
	if m := portEnvRe.FindStringSubmatch(script); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil && validPort(n) {
			return n
		}
	}
	return 0
}

func validPort(n int) bool { return n >= 1 && n <= 65535 }

// PreviewURL returns the local preview URL for the detected port, or "" when the
// port is unknown.
func (s Server) PreviewURL() string {
	if !validPort(s.Port) {
		return ""
	}
	return "http://localhost:" + strconv.Itoa(s.Port)
}

// ShellCommand wraps command in the platform shell so `.cmd`/`.bat` shims and
// shell builtins resolve on every OS.
func ShellCommand(command string) (string, []string) {
	if runtime.GOOS == "windows" {
		return "cmd", []string{"/c", command}
	}
	return "sh", []string{"-c", command}
}

// WaitPort blocks until 127.0.0.1:port accepts a TCP connection or timeout
// elapses. A listener bound to all interfaces is reachable via loopback.
func WaitPort(port int, timeout time.Duration) error {
	if !validPort(port) {
		return fmt.Errorf("invalid port %d", port)
	}
	deadline := time.Now().Add(timeout)
	for {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), time.Second)
		if err == nil {
			_ = conn.Close()
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("port %d did not open within %s", port, timeout)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// Start launches the detected server in the background, writing its output to
// logPath. The process outlives this one; the caller must not Wait on it for the
// server to keep running.
func Start(s Server, dir, logPath string) (*exec.Cmd, error) {
	if strings.TrimSpace(s.Command) == "" {
		return nil, fmt.Errorf("no server command to start")
	}
	f, err := os.Create(logPath)
	if err != nil {
		return nil, err
	}
	name, args := ShellCommand(s.Command)
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stdout = f
	cmd.Stderr = f
	if err := cmd.Start(); err != nil {
		_ = f.Close()
		return nil, err
	}
	_ = f.Close()
	return cmd, nil
}

// envPort reads PORT from .env files next to the project, or 0 if absent.
func envPort(dir string) int {
	for _, name := range []string{".env", "env"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			key, value, ok := strings.Cut(line, "=")
			if !ok || strings.TrimSpace(key) != "PORT" {
				continue
			}
			if n, err := strconv.Atoi(strings.Trim(strings.TrimSpace(value), `"'`)); err == nil && validPort(n) {
				return n
			}
		}
	}
	return 0
}
