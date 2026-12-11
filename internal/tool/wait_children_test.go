package tool

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/parallel"
)

func waitArgs(t *testing.T, ids []string, timeoutSec int) json.RawMessage {
	t.Helper()
	body := map[string]any{}
	if ids != nil {
		body["ids"] = ids
	}
	if timeoutSec != 0 {
		body["timeout_sec"] = timeoutSec
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func waitChildren(t *testing.T, res Result) []parallel.ChildState {
	t.Helper()
	var out struct {
		Children []parallel.ChildState `json:"children"`
	}
	if err := json.Unmarshal([]byte(res.Output), &out); err != nil {
		t.Fatalf("output %q: %v", res.Output, err)
	}
	return out.Children
}

func TestWaitChildrenNoChildren(t *testing.T) {
	res, err := (WaitChildrenTool{Children: parallel.NewChildren()}).Run(context.Background(), waitArgs(t, nil, 0))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Title != "wait_children" {
		t.Fatalf("title = %q", res.Title)
	}
	if children := waitChildren(t, res); len(children) != 0 {
		t.Fatalf("children = %v", children)
	}
	if strings.TrimSpace(res.Output) != `{"children":[]}` {
		t.Fatalf("output = %q", res.Output)
	}
}

func TestWaitChildrenOneChildFinishes(t *testing.T) {
	children := parallel.NewChildren()
	children.Start("a")
	go func() {
		time.Sleep(20 * time.Millisecond)
		children.Finish("a", parallel.StatusDone, 0, "ok")
	}()
	start := time.Now()
	res, err := (WaitChildrenTool{Children: children}).Run(context.Background(), waitArgs(t, nil, 0))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("wait took %s; completion should wake the park", elapsed)
	}
	got := waitChildren(t, res)
	if len(got) != 1 || got[0].ID != "a" || got[0].Status != parallel.StatusDone || got[0].Summary != "ok" {
		t.Fatalf("children = %+v", got)
	}
	if got[0].ExitCode == nil || *got[0].ExitCode != 0 {
		t.Fatalf("exit_code = %v", got[0].ExitCode)
	}
}

func TestWaitChildrenMixedStates(t *testing.T) {
	children := parallel.NewChildren()
	children.Start("a")
	children.Start("b")
	children.Finish("a", parallel.StatusFailed, 1, "boom")
	res, err := (WaitChildrenTool{Children: children}).Run(context.Background(), waitArgs(t, []string{"b", "a"}, 1))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	got := waitChildren(t, res)
	if len(got) != 2 {
		t.Fatalf("children = %+v", got)
	}
	if got[0].ID != "b" || got[0].Status != parallel.StatusRunning || got[0].ExitCode != nil {
		t.Fatalf("running child = %+v", got[0])
	}
	if got[1].ID != "a" || got[1].Status != parallel.StatusFailed || *got[1].ExitCode != 1 {
		t.Fatalf("finished child = %+v", got[1])
	}
}

func TestWaitChildrenTimeout(t *testing.T) {
	children := parallel.NewChildren()
	children.Start("slow")
	start := time.Now()
	res, err := (WaitChildrenTool{Children: children}).Run(context.Background(), waitArgs(t, nil, 1))
	if err != nil {
		t.Fatalf("timeout must not be an error: %v", err)
	}
	if elapsed := time.Since(start); elapsed < 900*time.Millisecond || elapsed > 3*time.Second {
		t.Fatalf("timeout elapsed = %s", elapsed)
	}
	got := waitChildren(t, res)
	if len(got) != 1 || got[0].Status != parallel.StatusRunning || got[0].ExitCode != nil {
		t.Fatalf("children = %+v", got)
	}
}

func TestWaitChildrenAborted(t *testing.T) {
	children := parallel.NewChildren()
	children.Start("a")
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	_, err := (WaitChildrenTool{Children: children}).Run(ctx, waitArgs(t, nil, 0))
	if err == nil || !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "aborted") {
		t.Fatalf("err = %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("abort took %s; cancellation should wake the park", elapsed)
	}
}

func TestWaitChildrenFromContext(t *testing.T) {
	children := parallel.NewChildren()
	children.Start("ctx-child")
	children.Finish("ctx-child", parallel.StatusDone, 0, "done")
	ctx := WithChildren(context.Background(), children)
	res, err := (WaitChildrenTool{}).Run(ctx, waitArgs(t, nil, 0))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := waitChildren(t, res); len(got) != 1 || got[0].ID != "ctx-child" {
		t.Fatalf("children = %+v", got)
	}
}

func TestWaitChildrenUnavailable(t *testing.T) {
	_, err := (WaitChildrenTool{}).Run(context.Background(), waitArgs(t, nil, 0))
	if !errors.Is(err, ErrWaitChildrenUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

func TestWaitChildrenUnknownID(t *testing.T) {
	_, err := (WaitChildrenTool{Children: parallel.NewChildren()}).Run(context.Background(), waitArgs(t, []string{"ghost"}, 1))
	if !errors.Is(err, parallel.ErrUnknownChild) {
		t.Fatalf("err = %v", err)
	}
}

func TestWaitChildrenRejectsBadTimeout(t *testing.T) {
	children := parallel.NewChildren()
	for _, sec := range []int{-1, 3601} {
		if _, err := (WaitChildrenTool{Children: children}).Run(context.Background(), waitArgs(t, nil, sec)); err == nil {
			t.Fatalf("timeout_sec=%d should be rejected", sec)
		}
	}
}

func TestWaitChildrenRegistration(t *testing.T) {
	ws := mustWS(t)
	for _, reg := range []*Registry{DefaultRegistry(ws), ReadOnlyRegistry(ws)} {
		if _, ok := reg.Get("wait_children"); !ok {
			t.Fatalf("wait_children is missing from %v", reg.Names())
		}
	}
}
