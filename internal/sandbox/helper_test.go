package sandbox

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestMain doubles as the sandboxed helper process. The child is launched as
// "<test binary> sandbox-helper <mode> ..." so no environment marker is needed
// (the sandbox deliberately strips environment variables).
func TestMain(m *testing.M) {
	if mode, args, ok := helperInvocation(os.Args); ok {
		os.Exit(runHelper(mode, args))
	}
	os.Exit(m.Run())
}

func helperInvocation(args []string) (string, []string, bool) {
	for i, arg := range args {
		if arg != "sandbox-helper" {
			continue
		}
		if i+1 >= len(args) {
			return "", nil, true
		}
		return args[i+1], args[i+2:], true
	}
	return "", nil, false
}

func runHelper(mode string, args []string) int {
	switch mode {
	case "env":
		for _, name := range args {
			fmt.Printf("%s=%s\n", name, os.Getenv(name))
		}
		return 0
	case "echo":
		fmt.Println(strings.Join(args, " "))
		return 0
	case "sleep":
		if len(args) < 1 {
			return 2
		}
		sec, err := strconv.Atoi(args[0])
		if err != nil {
			return 2
		}
		if len(args) > 1 {
			_ = os.WriteFile(args[1], []byte(strconv.Itoa(os.Getpid())), 0o644)
		}
		time.Sleep(time.Duration(sec) * time.Second)
		return 0
	case "write":
		for _, path := range args {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			if err := os.WriteFile(path, []byte("helper\n"), 0o644); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
		}
		return 0
	case "spawn":
		if len(args) < 1 {
			return 2
		}
		sec := "30"
		if len(args) > 1 {
			sec = args[1]
		}
		cmd := exec.Command(os.Args[0], "sandbox-helper", "sleep", sec, args[0])
		cmd.Stdout = nil
		cmd.Stderr = nil
		if err := cmd.Start(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if err := os.WriteFile(args[0], []byte(strconv.Itoa(cmd.Process.Pid)), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	case "tree":
		if len(args) < 1 {
			return 2
		}
		sec := "30"
		if len(args) > 1 {
			sec = args[1]
		}
		cmd := exec.Command(os.Args[0], "sandbox-helper", "sleep", sec, args[0])
		cmd.Stdout = nil
		cmd.Stderr = nil
		if err := cmd.Start(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if err := os.WriteFile(args[0], []byte(strconv.Itoa(cmd.Process.Pid)), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		time.Sleep(30 * time.Second)
		return 0
	case "bulk":
		if len(args) < 1 {
			return 2
		}
		n, err := strconv.Atoi(args[0])
		if err != nil || n < 0 {
			return 2
		}
		stream := os.Stdout
		if len(args) > 1 && args[1] == "stderr" {
			stream = os.Stderr
		}
		chunk := bytes.Repeat([]byte("x"), 32*1024)
		for n > 0 {
			take := len(chunk)
			if n < take {
				take = n
			}
			if _, err := stream.Write(chunk[:take]); err != nil {
				return 1
			}
			n -= take
		}
		return 0
	case "hold":
		if len(args) < 3 {
			return 2
		}
		if err := os.WriteFile(args[0], []byte(strconv.Itoa(os.Getpid())), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(args[1]); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if err := os.WriteFile(args[2], []byte("helper\n"), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	case "memory":
		if len(args) < 1 {
			return 2
		}
		mb, err := strconv.Atoi(args[0])
		if err != nil {
			return 2
		}
		buf := make([]byte, mb*1024*1024)
		for i := 0; i < len(buf); i += 4096 {
			buf[i] = 1
		}
		fmt.Println("allocation succeeded")
		return 0
	default:
		return 2
	}
}

func helperArgs(mode string, args ...string) []string {
	argv := []string{os.Args[0], "sandbox-helper", mode}
	return append(argv, args...)
}
