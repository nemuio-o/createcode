package devserver

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDetectNodeScriptPreference(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "package.json", `{"scripts":{"start":"node server.js","dev":"vite"}}`)
	s, ok := Detect(dir)
	if !ok {
		t.Fatal("expected detection")
	}
	if s.Script != "dev" || s.Command != "npm run dev" || s.Manager != "npm" {
		t.Fatalf("server = %+v", s)
	}
	if s.Source != "package.json:dev" {
		t.Fatalf("source = %q", s.Source)
	}
}

func TestDetectNodeManagerPreference(t *testing.T) {
	cases := []struct{ file, want string }{
		{"pnpm-lock.yaml", "pnpm"},
		{"yarn.lock", "yarn"},
		{"bun.lockb", "bun"},
	}
	for _, tc := range cases {
		dir := t.TempDir()
		write(t, dir, "package.json", `{"scripts":{"dev":"next dev"}}`)
		write(t, dir, tc.file, "")
		if s, ok := Detect(dir); !ok || s.Manager != tc.want {
			t.Fatalf("%s: server = %+v ok=%v", tc.file, s, ok)
		}
	}
}

func TestDetectNodePortFromScript(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "package.json", `{"scripts":{"dev":"next dev --port 4000"}}`)
	if s, _ := Detect(dir); s.Port != 4000 {
		t.Fatalf("port = %d", s.Port)
	}
	dir2 := t.TempDir()
	write(t, dir2, "package.json", `{"scripts":{"dev":"vite -p 7777"}}`)
	if s, _ := Detect(dir2); s.Port != 7777 {
		t.Fatalf("port = %d", s.Port)
	}
	dir3 := t.TempDir()
	write(t, dir3, "package.json", `{"scripts":{"dev":"PORT=9000 node server.js"}}`)
	if s, _ := Detect(dir3); s.Port != 9000 {
		t.Fatalf("port = %d", s.Port)
	}
}

func TestDetectNodePortFromEnvFile(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "package.json", `{"scripts":{"dev":"node server.js"}}`)
	write(t, dir, ".env", "# comment\nPORT=3210\n")
	if s, _ := Detect(dir); s.Port != 3210 {
		t.Fatalf("port = %d", s.Port)
	}
}

func TestDetectDjango(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "manage.py", "")
	s, ok := Detect(dir)
	if !ok || s.Command != "python manage.py runserver" || s.Port != 8000 {
		t.Fatalf("server = %+v ok=%v", s, ok)
	}
}

func TestDetectNothing(t *testing.T) {
	if _, ok := Detect(t.TempDir()); ok {
		t.Fatal("expected no detection")
	}
}

func TestDetectNodeWithoutRunScript(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "package.json", `{"scripts":{"test":"vitest"}}`)
	if _, ok := Detect(dir); ok {
		t.Fatal("expected no detection without a dev/start/serve script")
	}
}

func TestDetectToleratesBOM(t *testing.T) {
	dir := t.TempDir()
	content := append([]byte("\xef\xbb\xbf"), []byte(`{"scripts":{"dev":"vite"}}`)...)
	if err := os.WriteFile(filepath.Join(dir, "package.json"), content, 0o644); err != nil {
		t.Fatal(err)
	}
	if s, ok := Detect(dir); !ok || s.Command != "npm run dev" {
		t.Fatalf("BOM should be tolerated, got %+v ok=%v", s, ok)
	}
}

func TestDetectScriptOrderAndCommandForm(t *testing.T) {
	// serve is chosen when dev/start are absent; develop last.
	dir := t.TempDir()
	write(t, dir, "package.json", `{"scripts":{"develop":"x","serve":"s"}}`)
	if s, _ := Detect(dir); s.Script != "serve" {
		t.Fatalf("script = %q", s.Script)
	}
	// Command is always "<manager> run <script>".
	dir2 := t.TempDir()
	write(t, dir2, "package.json", `{"scripts":{"dev":"vite"}}`)
	write(t, dir2, "yarn.lock", "")
	if s, _ := Detect(dir2); s.Command != "yarn run dev" {
		t.Fatalf("command = %q", s.Command)
	}
}

func TestDetectPortEqualsForm(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "package.json", `{"scripts":{"dev":"next dev --port=8080"}}`)
	if s, _ := Detect(dir); s.Port != 8080 {
		t.Fatalf("port = %d", s.Port)
	}
}

func TestDetectScriptPortBeatsEnvFile(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "package.json", `{"scripts":{"dev":"vite -p 6001"}}`)
	write(t, dir, ".env", "PORT=6002\n")
	if s, _ := Detect(dir); s.Port != 6001 {
		t.Fatalf("script port should win, got %d", s.Port)
	}
}

func TestDetectEnvFileWithoutDot(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "package.json", `{"scripts":{"dev":"node server.js"}}`)
	write(t, dir, "env", "PORT=3333\n")
	if s, _ := Detect(dir); s.Port != 3333 {
		t.Fatalf("port = %d", s.Port)
	}
}

func TestDetectBunLock(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "package.json", `{"scripts":{"dev":"vite"}}`)
	write(t, dir, "bun.lock", "")
	if s, _ := Detect(dir); s.Manager != "bun" {
		t.Fatalf("manager = %q", s.Manager)
	}
}

func TestParsePortRejectsOutOfRange(t *testing.T) {
	if p := parsePort("dev --port 70000"); p != 0 {
		t.Fatalf("out-of-range port accepted: %d", p)
	}
	if p := parsePort("dev --port 0"); p != 0 {
		t.Fatalf("zero port accepted: %d", p)
	}
}

func TestPreviewURL(t *testing.T) {
	if got := (Server{Port: 5173}).PreviewURL(); got != "http://localhost:5173" {
		t.Fatalf("url = %q", got)
	}
	if got := (Server{Port: 0}).PreviewURL(); got != "" {
		t.Fatalf("zero port should yield empty url, got %q", got)
	}
}

func TestShellCommand(t *testing.T) {
	name, args := ShellCommand("pnpm run dev")
	if len(args) != 2 || args[1] != "pnpm run dev" {
		t.Fatalf("args = %v", args)
	}
	if runtime.GOOS == "windows" {
		if name != "cmd" || args[0] != "/c" {
			t.Fatalf("windows shell = %q %v", name, args)
		}
	} else if name != "sh" || args[0] != "-c" {
		t.Fatalf("posix shell = %q %v", name, args)
	}
}

func TestWaitPortReturnsWhenOpen(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	if err := WaitPort(port, 2*time.Second); err != nil {
		t.Fatalf("WaitPort on a live listener: %v", err)
	}
}

func TestWaitPortTimesOut(t *testing.T) {
	// Grab a free port, then close the listener so nothing is listening.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	if err := WaitPort(port, 400*time.Millisecond); err == nil {
		t.Fatal("expected a timeout error when nothing is listening")
	}
	if err := WaitPort(0, time.Second); err == nil {
		t.Fatal("expected an error for an invalid port")
	}
}
