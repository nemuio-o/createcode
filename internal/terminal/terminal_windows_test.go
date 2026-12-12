package terminal

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func waitFileContents(t *testing.T, path string, want []string) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil {
			contents := string(data)
			if strings.Contains(strings.ReplaceAll(contents, "\r", ""), strings.Join(want, "\n")) {
				return contents
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	data, _ := os.ReadFile(path)
	t.Fatalf("command side effects missing %v: %q", want, data)
	return ""
}

func TestConPTYSequentialInputsExecuteExactlyOnce(t *testing.T) {
	m := NewManager()
	defer m.Close()
	dir := t.TempDir()
	state, err := m.Create(context.Background(), dir, "", 100, 30)
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, "execution-markers.txt")
	first := "S9_FIRST_" + fmt.Sprint(time.Now().UnixNano())
	second := "S9_SECOND_" + fmt.Sprint(time.Now().UnixNano())
	if err := m.Input(state.ID, "echo "+first+">execution-markers.txt\r"); err != nil {
		t.Fatal(err)
	}
	if err := m.Input(state.ID, "echo "+second+">>execution-markers.txt\r"); err != nil {
		t.Fatal(err)
	}
	contents := waitFileContents(t, marker, []string{first, second})
	if strings.Count(contents, first) != 1 || strings.Count(contents, second) != 1 {
		t.Fatalf("command side effect repeated: %q", contents)
	}
}

func TestWindowsProcessInputRunsOnceAfterConPTYStartup(t *testing.T) {
	dir := t.TempDir()
	process, err := startProcess(dir, 100, 30)
	if err != nil {
		t.Fatal(err)
	}
	defer process.Close()
	ready := make(chan struct{})
	go func() {
		buffer := make([]byte, 4096)
		var output strings.Builder
		for {
			n, readErr := process.Read(buffer)
			if n > 0 {
				output.Write(buffer[:n])
				if strings.Contains(output.String(), ">") {
					close(ready)
					return
				}
			}
			if readErr != nil {
				return
			}
		}
	}()
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		t.Fatal("ConPTY startup prompt was not observed")
	}
	if !process.(*ptyProcess).filter.win32Input.Load() {
		t.Fatal("Win32 input mode was not observed before initial input")
	}
	if _, err := process.Write([]byte("echo S9_DIRECT_MARKER>direct.txt\r")); err != nil {
		t.Fatalf("direct ConPTY write: %v", err)
	}
	waitFileContents(t, filepath.Join(dir, "direct.txt"), []string{"S9_DIRECT_MARKER"})
}

func TestConPTYBurstInputsAndResizeExecuteExactlyOnce(t *testing.T) {
	m := NewManager()
	defer m.Close()
	dir := t.TempDir()
	state, err := m.Create(context.Background(), dir, "", 100, 30)
	if err != nil {
		t.Fatal(err)
	}
	markers := make([]string, 20)
	for i := range markers {
		markers[i] = fmt.Sprintf("S9_BURST_%02d_%d", i, time.Now().UnixNano())
		if err := m.Input(state.ID, "echo "+markers[i]+">>burst.txt\r"); err != nil {
			t.Fatalf("input %d: %v", i, err)
		}
		if i%4 == 0 {
			if err := m.Resize(state.ID, 100+i, 30); err != nil {
				t.Fatalf("resize after input %d: %v", i, err)
			}
		}
	}
	contents := waitFileContents(t, filepath.Join(dir, "burst.txt"), markers)
	contents = strings.ReplaceAll(contents, "\r", "")
	previous := -1
	for _, marker := range markers {
		if strings.Count(contents, marker) != 1 {
			t.Fatalf("marker count is not one for %q: %q", marker, contents)
		}
		position := strings.Index(contents, marker)
		if position <= previous {
			t.Fatalf("command order changed at %q: %q", marker, contents)
		}
		previous = position
	}
	long := strings.Repeat("A", 2048)
	if err := m.Input(state.ID, "echo "+long+">long.txt\r"); err != nil {
		t.Fatal(err)
	}
	waitFileContents(t, filepath.Join(dir, "long.txt"), []string{long})
}

func TestConPTYInputTerminatorVariantsExecuteExactlyOnce(t *testing.T) {
	for name, terminator := range map[string]string{"cr": "\r", "lf": "\n", "crlf": "\r\n"} {
		t.Run(name, func(t *testing.T) {
			m := NewManager()
			defer m.Close()
			dir := t.TempDir()
			state, err := m.Create(context.Background(), dir, "", 100, 30)
			if err != nil {
				t.Fatal(err)
			}
			marker := "S12_" + name + "_" + fmt.Sprint(time.Now().UnixNano())
			command := "echo " + marker + ">" + name + ".txt" + terminator
			if err := m.Input(state.ID, command); err != nil {
				t.Fatalf("input: %v", err)
			}
			contents := waitFileContents(t, filepath.Join(dir, name+".txt"), []string{marker})
			if strings.Count(contents, marker) != 1 {
				t.Fatalf("marker executed more than once: %q", contents)
			}
		})
	}
}

func TestConPTYSeparateWriteBoundariesExecuteExactlyOnce(t *testing.T) {
	t.Run("split CRLF", func(t *testing.T) {
		m := NewManager()
		defer m.Close()
		dir := t.TempDir()
		state, err := m.Create(context.Background(), dir, "", 100, 30)
		if err != nil {
			t.Fatal(err)
		}
		marker := "S12_SPLIT_CRLF_" + fmt.Sprint(time.Now().UnixNano())
		if err := m.Input(state.ID, "echo "+marker+">split-crlf.txt"); err != nil {
			t.Fatal(err)
		}
		if err := m.Input(state.ID, "\r"); err != nil {
			t.Fatal(err)
		}
		if err := m.Input(state.ID, "\n"); err != nil {
			t.Fatal(err)
		}
		contents := waitFileContents(t, filepath.Join(dir, "split-crlf.txt"), []string{marker})
		if strings.Count(contents, marker) != 1 {
			t.Fatalf("split CRLF repeated a command side effect: %q", contents)
		}
	})

	t.Run("CR then next input starts with LF", func(t *testing.T) {
		m := NewManager()
		defer m.Close()
		dir := t.TempDir()
		state, err := m.Create(context.Background(), dir, "", 100, 30)
		if err != nil {
			t.Fatal(err)
		}
		first := "S12_CR_FIRST_" + fmt.Sprint(time.Now().UnixNano())
		second := "S12_LF_SECOND_" + fmt.Sprint(time.Now().UnixNano())
		if err := m.Input(state.ID, "echo "+first+">first.txt\r"); err != nil {
			t.Fatal(err)
		}
		if err := m.Input(state.ID, "\necho "+second+">second.txt\r"); err != nil {
			t.Fatal(err)
		}
		firstContents := waitFileContents(t, filepath.Join(dir, "first.txt"), []string{first})
		secondContents := waitFileContents(t, filepath.Join(dir, "second.txt"), []string{second})
		if strings.Count(firstContents, first) != 1 || strings.Count(secondContents, second) != 1 {
			t.Fatalf("separated inputs repeated a command side effect: first=%q second=%q", firstContents, secondContents)
		}
	})

	t.Run("long Unicode with CRLF", func(t *testing.T) {
		m := NewManager()
		defer m.Close()
		dir := t.TempDir()
		state, err := m.Create(context.Background(), dir, "", 100, 30)
		if err != nil {
			t.Fatal(err)
		}
		if err := m.Input(state.ID, "chcp 65001>nul\r"); err != nil {
			t.Fatal(err)
		}
		marker := strings.Repeat("日", 1024)
		if err := m.Input(state.ID, "echo "+marker+">unicode-long.txt\r\n"); err != nil {
			t.Fatal(err)
		}
		contents := waitFileContents(t, filepath.Join(dir, "unicode-long.txt"), []string{marker})
		if strings.Count(contents, marker) != 1 {
			t.Fatalf("long Unicode input was duplicated or corrupted: marker count=%d", strings.Count(contents, marker))
		}
	})
}

func TestConPTYParallelInputsAndResizeExecuteExactlyOnce(t *testing.T) {
	m := NewManager()
	defer m.Close()
	dir := t.TempDir()
	state, err := m.Create(context.Background(), dir, "", 100, 30)
	if err != nil {
		t.Fatal(err)
	}
	const inputCount = 16
	markers := make([]string, inputCount)
	start := make(chan struct{})
	results := make(chan error, inputCount)
	for i := range markers {
		markers[i] = fmt.Sprintf("S12_PARALLEL_%02d_%d", i, time.Now().UnixNano())
		go func(i int) {
			<-start
			results <- m.Input(state.ID, "echo "+markers[i]+">>parallel.txt\r")
		}(i)
	}
	resizeDone := make(chan error, 1)
	go func() {
		<-start
		for i := 0; i < inputCount; i++ {
			if err := m.Resize(state.ID, 100+i, 30); err != nil {
				resizeDone <- err
				return
			}
		}
		resizeDone <- nil
	}()
	close(start)
	for i := 0; i < inputCount; i++ {
		if err := <-results; err != nil {
			t.Fatalf("input failed: %v", err)
		}
	}
	if err := <-resizeDone; err != nil {
		t.Fatalf("resize failed: %v", err)
	}
	path := filepath.Join(dir, "parallel.txt")
	deadline := time.Now().Add(10 * time.Second)
	var contents string
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil {
			contents = string(data)
			allPresent := true
			for _, marker := range markers {
				if !strings.Contains(contents, marker) {
					allPresent = false
					break
				}
			}
			if allPresent {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	for _, marker := range markers {
		if !strings.Contains(contents, marker) {
			t.Fatalf("parallel command side effect missing %q: %q", marker, contents)
		}
	}
	for _, marker := range markers {
		if strings.Count(contents, marker) != 1 {
			t.Fatalf("marker count is not one for %q: %q", marker, contents)
		}
	}
}

func TestConPTYPersistsInputResizeAndStop(t *testing.T) {
	m := NewManager()
	defer m.Close()
	dir := t.TempDir()
	state, err := m.Create(context.Background(), dir, "session", 100, 30)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.Input(state.ID, "set CREATECODE_TERMINAL_TEST=persistent\r"); err != nil {
		t.Fatal(err)
	}
	if err = m.Input(state.ID, "echo CHECK_%CREATECODE_TERMINAL_TEST%_DONE>persistent.txt\r"); err != nil {
		t.Fatal(err)
	}
	waitFileContents(t, filepath.Join(dir, "persistent.txt"), []string{"CHECK_persistent_DONE"})
	if err = m.Input(state.ID, "chcp 65001>nul\r"); err != nil {
		t.Fatal(err)
	}
	if err = m.Input(state.ID, "echo TERMINAL_日本語_DONE>unicode.txt\r"); err != nil {
		t.Fatal(err)
	}
	waitFileContents(t, filepath.Join(dir, "unicode.txt"), []string{"TERMINAL_日本語_DONE"})
	items := m.List(dir, "session")
	if len(items) != 1 || items[0].Status != "running" {
		t.Fatalf("reattach %v", items)
	}
	if err = m.Resize(state.ID, 120, 40); err != nil {
		t.Fatal(err)
	}
	resized, _ := m.Get(state.ID)
	if resized.Cols != 120 || resized.Rows != 40 {
		t.Fatal("resize not reflected")
	}
	if err = m.Stop(state.ID); err != nil {
		t.Fatal(err)
	}
	stopped, _ := m.Get(state.ID)
	if stopped.Status != "stopped" {
		t.Fatal("terminal did not stop")
	}
	if err = m.Input(state.ID, "echo impossible\r"); err == nil {
		t.Fatal("accepted stopped input")
	}
}

func TestConPTYNaturalExit(t *testing.T) {
	m := NewManager()
	defer m.Close()
	state, err := m.Create(context.Background(), t.TempDir(), "", 80, 25)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.Input(state.ID, "exit\r"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		current, _ := m.Get(state.ID)
		if current.Status == "exited" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("natural exit still marked running")
}
