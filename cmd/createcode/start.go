package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/client"
	"github.com/nemuio-o/createcode/internal/cliui"
	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/model"
)

const startDefaultBase = "http://127.0.0.1:8090"

// startCmd is the zero-argument launcher: pick CLI or GUI, make sure the local
// server is running, and hand off. The token and provider key are read from
// their saved locations, so the only input is the CLI/GUI choice.
func startCmd(args []string) error {
	base := startDefaultBase
	cli, gui, noServer, serverSet := false, false, false, false
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--cli":
			cli = true
		case args[i] == "--gui":
			gui = true
		case args[i] == "--no-server":
			noServer = true
		case args[i] == "--server":
			if i+1 >= len(args) {
				return errors.New("--server requires a URL")
			}
			i++
			base = args[i]
			serverSet = true
		case strings.HasPrefix(args[i], "--server="):
			base = strings.TrimPrefix(args[i], "--server=")
			serverSet = true
		default:
			return fmt.Errorf("usage: createcode [--cli | --gui] [--server URL] [--no-server]")
		}
	}

	mode, launcher, err := startMode(cli, gui)
	if err != nil {
		return err
	}
	if mode == "" {
		return nil
	}
	if mode == "cli" && !serverSet {
		// The rich CLI runs in-process; no server or token is needed.
		args := []string{"--local"}
		if launcher {
			args = append(args, "--brief")
		}
		return chatCmd(args)
	}
	if !noServer {
		if err := ensureLocalServer(base); err != nil {
			return err
		}
	} else if !serverHealthy(base) {
		return fmt.Errorf("server %s is not reachable", base)
	}

	switch mode {
	case "cli":
		return chatCmd([]string{"--server", base})
	default:
		return launchDesktop(base)
	}
}

func startMode(cli, gui bool) (string, bool, error) {
	if cli && gui {
		return "", false, errors.New("choose one of --cli or --gui")
	}
	if cli {
		return "cli", false, nil
	}
	if gui {
		return "gui", false, nil
	}
	if !stdinIsTerminal() {
		return "cli", false, nil
	}
	out := os.Stderr
	if cliui.IsTTY(os.Stdout) {
		out = os.Stdout
	}
	term := cliui.New(os.Stdin, out, os.Stderr)
	defer term.Close()
	cwd, _ := os.Getwd()
	cfg := config.Resolve()
	models := modelSummary(cfg.Model)
	if count := len(model.All()); count > 0 {
		models += fmt.Sprintf("  ·  %d available", count)
	}
	term.Theme().Launcher(term.Out, buildVersion, models, compactHome(cwd), term.Width()-4)
	choice, err := cliui.Select(term, "Start CreateCode", []string{
		"CLI  ·  terminal chat in this folder",
		"GUI  ·  desktop app",
	})
	if err != nil {
		return "", false, err
	}
	if choice < 0 {
		return "", false, nil
	}
	if choice == 1 {
		return "gui", true, nil
	}
	return "cli", true, nil
}

func modelSummary(id string) string {
	if strings.TrimSpace(id) == "" {
		return "default"
	}
	if m, ok := model.Resolve(id); ok {
		return m.Name + " (" + m.ID + ")"
	}
	return id
}

func readChoiceLine() string {
	var out []byte
	buf := make([]byte, 1)
	for {
		n, err := os.Stdin.Read(buf)
		if n > 0 {
			if buf[0] == '\n' {
				break
			}
			if buf[0] != '\r' {
				out = append(out, buf[0])
			}
		}
		if err != nil {
			break
		}
	}
	return string(out)
}

func serverHealthy(base string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return client.FromEnvURL(base).Health(ctx) == nil
}

func ensureLocalServer(base string) error {
	if serverHealthy(base) {
		return nil
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return fmt.Errorf("invalid server URL %q", base)
	}
	if !isLoopbackHostname(u.Hostname()) {
		return fmt.Errorf("server %s is not reachable; start it with `createcode serve --addr %s`", base, u.Host)
	}
	addr := u.Host
	if u.Port() == "" {
		addr = u.Hostname() + ":8090"
	}

	self, err := os.Executable()
	if err != nil {
		return err
	}
	serverExe := filepath.Join(filepath.Dir(self), "createcode-server.exe")
	command := self
	commandArgs := []string{"serve", "--addr", addr}
	if _, statErr := os.Stat(serverExe); statErr == nil {
		command = serverExe
		commandArgs = []string{"--addr", addr}
	}
	cmd := exec.Command(command, commandArgs...)
	cmd.Env = os.Environ()
	detach(cmd)
	if log, logErr := openServerLog(); logErr == nil {
		cmd.Stdout = log
		cmd.Stderr = log
		defer log.Close()
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("could not start the local server: %w", err)
	}
	_ = cmd.Process.Release()

	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if serverHealthy(base) {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("local server did not become ready on %s", base)
}

func openServerLog() (*os.File, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(home, ".createcode")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return os.OpenFile(filepath.Join(dir, "local-server.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
}

func isLoopbackHostname(host string) bool {
	host = strings.TrimSpace(strings.ToLower(host))
	if host == "localhost" {
		return true
	}
	return strings.HasPrefix(host, "127.") || host == "::1" || host == "[::1]"
}

func launchDesktop(base string) error {
	exe, err := findDesktopBinary()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "CREATECODE_URL="+base)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("could not start the desktop app: %w", err)
	}
	fmt.Printf("CreateCode GUI started (pid %d).\n", cmd.Process.Pid)
	_ = cmd.Process.Release()
	return nil
}

func findDesktopBinary() (string, error) {
	candidates := make([]string, 0, 6)
	if env := strings.TrimSpace(os.Getenv("CREATECODE_DESKTOP_BIN")); env != "" {
		candidates = append(candidates, env)
	}
	if self, err := os.Executable(); err == nil {
		dir := filepath.Dir(self)
		candidates = append(candidates,
			filepath.Join(dir, "createcode-desktop.exe"),
			filepath.Join(dir, "..", "desktop", "createcode-desktop.exe"),
			filepath.Join(dir, "..", "..", "desktop", "createcode-desktop.exe"),
		)
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(wd, "desktop", "createcode-desktop.exe"),
			filepath.Join(wd, "createcode-desktop.exe"),
		)
	}
	for _, candidate := range candidates {
		abs, err := filepath.Abs(candidate)
		if err != nil {
			continue
		}
		if info, err := os.Stat(abs); err == nil && !info.IsDir() {
			return abs, nil
		}
	}
	return "", errors.New("desktop binary not found; set CREATECODE_DESKTOP_BIN or build desktop/")
}
