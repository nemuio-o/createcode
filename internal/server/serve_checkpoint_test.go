package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/checkpoint"
)

func TestCheckpointAndRevertEndpoints(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	dir := t.TempDir()
	id, err := s.st.CreateSession(ctx, "t", dir, "")
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(target, []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	if err := cp.Save(ctx, id, "a.txt", true, []byte("one")); err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/sessions/" + id + "/checkpoints")
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Items    []map[string]any `json:"items"`
		Revision string           `json:"revision"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil || len(page.Items) != 1 || page.Items[0]["path"] != "a.txt" || page.Revision == "" {
		t.Fatalf("checkpoints = %+v, err = %v", page, err)
	}
	resp.Body.Close()
	revertBody, err := json.Marshal(map[string]string{"cwd": dir, "expectedRevision": page.Revision})
	if err != nil {
		t.Fatal(err)
	}

	resp, err = http.Post(ts.URL+"/api/v1/sessions/"+id+"/revert", "application/json",
		strings.NewReader(string(revertBody)))
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]int
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out["restored"] != 1 {
		t.Fatalf("revert = %+v, err = %v", out, err)
	}
	resp.Body.Close()

	got, err := os.ReadFile(target)
	if err != nil || string(got) != "one" {
		t.Fatalf("file = %q, err = %v (want restored to one)", got, err)
	}
}

func TestRevertCannotTargetAnotherSessionWorkspace(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	ownerRoot := t.TempDir()
	otherRoot := t.TempDir()
	id, err := s.st.CreateSession(ctx, "t", ownerRoot, "")
	if err != nil {
		t.Fatal(err)
	}
	for root, content := range map[string]string{ownerRoot: "changed", otherRoot: "keep"} {
		if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	if err := cp.Save(ctx, id, "a.txt", true, []byte("original")); err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	revision := readCheckpointPreview(t, ts.URL, id).Revision
	revertBody, err := json.Marshal(map[string]string{"cwd": otherRoot, "expectedRevision": revision})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Post(ts.URL+"/api/v1/sessions/"+id+"/revert", "application/json",
		strings.NewReader(string(revertBody)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("cross-workspace revert status = %d, want 409", resp.StatusCode)
	}
	for root, want := range map[string]string{ownerRoot: "changed", otherRoot: "keep"} {
		got, err := os.ReadFile(filepath.Join(root, "a.txt"))
		if err != nil || string(got) != want {
			t.Fatalf("%s file = %q, err = %v, want %q", root, got, err, want)
		}
	}

	revertBody, err = json.Marshal(map[string]string{"expectedRevision": revision})
	if err != nil {
		t.Fatal(err)
	}
	resp, err = http.Post(ts.URL+"/api/v1/sessions/"+id+"/revert", "application/json", strings.NewReader(string(revertBody)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("session-root revert status = %d, want 200", resp.StatusCode)
	}
	for root, want := range map[string]string{ownerRoot: "original", otherRoot: "keep"} {
		got, err := os.ReadFile(filepath.Join(root, "a.txt"))
		if err != nil || string(got) != want {
			t.Fatalf("%s file after session-root revert = %q, err = %v, want %q", root, got, err, want)
		}
	}
}

func TestCheckpointPreviewAndRestoreRejectRetargetedWorkspaceSymlink(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	parent := t.TempDir()
	originalRoot := filepath.Join(parent, "original")
	replacementRoot := filepath.Join(parent, "replacement")
	link := filepath.Join(parent, "workspace")
	for _, root := range []string{originalRoot, replacementRoot} {
		if err := os.MkdirAll(root, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := createDirectoryAlias(link, originalRoot); err != nil {
		t.Skipf("directory aliases unavailable: %v", err)
	}
	id, err := s.st.CreateSession(ctx, "retargeted workspace", link, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(originalRoot, "a.txt"), []byte("session edit"), 0o644); err != nil {
		t.Fatal(err)
	}
	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	if err := cp.SaveAtRoot(ctx, id, link, "a.txt", true, []byte("original content"), time.Now()); err != nil {
		t.Fatal(err)
	}
	entry, err := cp.Original(ctx, id)
	if err != nil || len(entry) != 1 {
		t.Fatalf("original checkpoint = %+v, err=%v", entry, err)
	}
	originalIdentity, err := checkpoint.WorkspaceRootIdentity(link)
	if err != nil || !strings.EqualFold(entry[0].WorkspaceRoot, originalIdentity) {
		t.Fatalf("saved workspace identity = %q, resolved = %q, err=%v", entry[0].WorkspaceRoot, originalIdentity, err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	preview := readCheckpointPreview(t, ts.URL, id)
	if len(preview.Items) != 1 {
		t.Fatalf("initial preview = %+v, want one changed file", preview)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := createDirectoryAlias(link, replacementRoot); err != nil {
		t.Fatal(err)
	}
	retargetedIdentity, err := checkpoint.WorkspaceRootIdentity(link)
	if err != nil || strings.EqualFold(originalIdentity, retargetedIdentity) {
		t.Fatalf("workspace alias did not retarget: before=%q after=%q err=%v", originalIdentity, retargetedIdentity, err)
	}
	if err := os.WriteFile(filepath.Join(replacementRoot, "a.txt"), []byte("unrelated workspace data"), 0o644); err != nil {
		t.Fatal(err)
	}
	revertBody, err := json.Marshal(map[string]string{"expectedRevision": preview.Revision})
	if err != nil {
		t.Fatal(err)
	}
	applyResp, err := http.Post(ts.URL+"/api/v1/sessions/"+id+"/revert", "application/json", strings.NewReader(string(revertBody)))
	if err != nil {
		t.Fatal(err)
	}
	applyBody, _ := io.ReadAll(applyResp.Body)
	applyResp.Body.Close()
	if applyResp.StatusCode != http.StatusConflict {
		t.Fatalf("retargeted workspace restore status = %d, want 409; body=%s", applyResp.StatusCode, applyBody)
	}
	resp, err := http.Get(ts.URL + "/api/v1/sessions/" + id + "/checkpoints")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("retargeted workspace preview status = %d, want 409; body=%s; sessionRoot=%q savedRoot=%q currentRoot=%q", resp.StatusCode, body, entry[0].WorkspaceRoot, link, retargetedIdentity)
	}
	for path, want := range map[string]string{
		filepath.Join(originalRoot, "a.txt"):    "session edit",
		filepath.Join(replacementRoot, "a.txt"): "unrelated workspace data",
	} {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Fatalf("%s = %q, err=%v, want unchanged %q", path, got, err, want)
		}
	}
}

func TestCheckpointPreviewRejectsLegacyCheckpointForAliasedWorkspace(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	parent := t.TempDir()
	root := filepath.Join(parent, "root")
	link := filepath.Join(parent, "workspace")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := createDirectoryAlias(link, root); err != nil {
		t.Skipf("directory aliases unavailable: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("current"), 0o644); err != nil {
		t.Fatal(err)
	}
	id, err := s.st.CreateSession(ctx, "legacy aliased checkpoint", link, "")
	if err != nil {
		t.Fatal(err)
	}
	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	if err := cp.Save(ctx, id, "a.txt", true, []byte("legacy snapshot")); err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/api/v1/sessions/" + id + "/checkpoints")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("legacy aliased checkpoint preview status = %d, want 409", resp.StatusCode)
	}
	if got, err := os.ReadFile(filepath.Join(root, "a.txt")); err != nil || string(got) != "current" {
		t.Fatalf("aliased workspace file = %q, err = %v, want unchanged", got, err)
	}
}

func createDirectoryAlias(link, target string) error {
	if runtime.GOOS == "windows" {
		return exec.Command("cmd.exe", "/c", "mklink", "/J", link, target).Run()
	}
	return os.Symlink(target, link)
}

func TestRevertRequiresCurrentPreviewAndRejectsReplay(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	root := t.TempDir()
	id, err := s.st.CreateSession(ctx, "t", root, "")
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "a.txt")
	if err := os.WriteFile(target, []byte("session edit"), 0o644); err != nil {
		t.Fatal(err)
	}
	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	if err := cp.Save(ctx, id, "a.txt", true, []byte("original")); err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	preview := readCheckpointPreview(t, ts.URL, id)
	if len(preview.Items) != 1 || preview.Items[0].Action != "modified" {
		t.Fatalf("preview = %+v, want one modified file", preview)
	}

	if err := os.WriteFile(target, []byte("later user edit"), 0o644); err != nil {
		t.Fatal(err)
	}
	postRevert := func(revision string) int {
		t.Helper()
		body, err := json.Marshal(map[string]string{"expectedRevision": revision})
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.Post(ts.URL+"/api/v1/sessions/"+id+"/revert", "application/json", strings.NewReader(string(body)))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}
	if status := postRevert(preview.Revision); status != http.StatusConflict {
		t.Fatalf("stale preview revert status = %d, want 409", status)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "later user edit" {
		t.Fatalf("stale preview overwrote later edit: %q, err=%v", got, err)
	}

	current := readCheckpointPreview(t, ts.URL, id)
	if current.Revision == preview.Revision || current.Items[0].Action != "modified" {
		t.Fatalf("current preview = %+v, want changed revision and modified file", current)
	}
	if status := postRevert(current.Revision); status != http.StatusOK {
		t.Fatalf("fresh preview revert status = %d, want 200", status)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "original" {
		t.Fatalf("restored file = %q, err=%v", got, err)
	}
	if err := os.WriteFile(target, []byte("edit after restore"), 0o644); err != nil {
		t.Fatal(err)
	}
	if status := postRevert(current.Revision); status != http.StatusConflict {
		t.Fatalf("replayed revert status = %d, want 409", status)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "edit after restore" {
		t.Fatalf("replayed revert overwrote later edit: %q, err=%v", got, err)
	}
}

func TestRevertRestoresOnlySelectedPreviewPaths(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	root := t.TempDir()
	id, err := s.st.CreateSession(ctx, "selective checkpoint restore", root, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"keep.txt", "restore.txt"} {
		if err := os.WriteFile(filepath.Join(root, path), []byte("session edit"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"keep.txt", "restore.txt"} {
		if err := cp.Save(ctx, id, path, true, []byte("original: "+path)); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	preview := readCheckpointPreview(t, ts.URL, id)
	post := func(paths []string) int {
		t.Helper()
		body, err := json.Marshal(map[string]any{"expectedRevision": preview.Revision, "selectedPaths": paths})
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.Post(ts.URL+"/api/v1/sessions/"+id+"/revert", "application/json", strings.NewReader(string(body)))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}
	if status := post([]string{"outside-preview.txt"}); status != http.StatusBadRequest {
		t.Fatalf("out-of-preview selection status = %d, want 400", status)
	}
	if status := post([]string{"restore.txt", "restore.txt"}); status != http.StatusBadRequest {
		t.Fatalf("duplicate selection status = %d, want 400", status)
	}
	if status := post([]string{"restore.txt"}); status != http.StatusOK {
		t.Fatalf("selected restore status = %d, want 200", status)
	}
	for path, want := range map[string]string{"restore.txt": "original: restore.txt", "keep.txt": "session edit"} {
		got, err := os.ReadFile(filepath.Join(root, path))
		if err != nil || string(got) != want {
			t.Fatalf("%s = %q, err=%v, want %q", path, got, err, want)
		}
	}
	remaining := readCheckpointPreview(t, ts.URL, id)
	if len(remaining.Items) != 2 || remaining.Items[0].Action != "modified" || remaining.Items[1].Action != "" {
		t.Fatalf("remaining preview = %+v, want only keep.txt changed", remaining)
	}
}

func TestCheckpointRestoreReportsAndRecoversFromPartialFailure(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	root := t.TempDir()
	id, err := s.st.CreateSession(ctx, "partial checkpoint restore", root, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("session edit"), 0o644); err != nil {
		t.Fatal(err)
	}
	blocker := filepath.Join(root, "z")
	if err := os.WriteFile(blocker, []byte("file blocks directory creation"), 0o644); err != nil {
		t.Fatal(err)
	}
	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	if err := cp.Save(ctx, id, "a.txt", true, []byte("a original")); err != nil {
		t.Fatal(err)
	}
	if err := cp.Save(ctx, id, "z/blocked.txt", true, []byte("z original")); err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	postRestore := func(revision string) (*http.Response, []byte) {
		t.Helper()
		body, err := json.Marshal(map[string]string{"expectedRevision": revision})
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.Post(ts.URL+"/api/v1/sessions/"+id+"/revert", "application/json", strings.NewReader(string(body)))
		if err != nil {
			t.Fatal(err)
		}
		payload, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		return resp, payload
	}

	initial := readCheckpointPreview(t, ts.URL, id)
	if len(initial.Items) != 2 {
		t.Fatalf("initial preview = %+v, want both changed paths", initial)
	}
	failed, problem := postRestore(initial.Revision)
	if failed.StatusCode != http.StatusInternalServerError {
		t.Fatalf("partial restore status = %d, body=%s; want 500", failed.StatusCode, problem)
	}
	var detail struct {
		Detail  string `json:"detail"`
		Restore struct {
			Restored int `json:"restored"`
			Deleted  int `json:"deleted"`
		} `json:"restore"`
	}
	if err := json.Unmarshal(problem, &detail); err != nil {
		t.Fatalf("decode partial restore problem %s: %v", problem, err)
	}
	for _, want := range []string{"restoring 1", "deleting 0", "refreshed preview"} {
		if !strings.Contains(detail.Detail, want) {
			t.Fatalf("partial restore detail = %q, want it to include %q", detail.Detail, want)
		}
	}
	if detail.Restore.Restored != 1 || detail.Restore.Deleted != 0 {
		t.Fatalf("structured partial restore status = %+v, want restored=1 deleted=0", detail.Restore)
	}
	if strings.Contains(string(problem), root) || strings.Contains(string(problem), "z/blocked.txt") || strings.Contains(strings.ToLower(string(problem)), "file exists") {
		t.Fatalf("partial restore response leaks a filesystem path or OS error: %s", problem)
	}
	if got, err := os.ReadFile(filepath.Join(root, "a.txt")); err != nil || string(got) != "a original" {
		t.Fatalf("first file = %q, err=%v; want the first restore applied", got, err)
	}
	if got, err := os.ReadFile(blocker); err != nil || string(got) != "file blocks directory creation" {
		t.Fatalf("blocking file = %q, err=%v; want it unchanged", got, err)
	}

	remaining := readCheckpointPreview(t, ts.URL, id)
	if len(remaining.Items) != 2 || remaining.Items[0].Path != "a.txt" || remaining.Items[0].Action != "" || remaining.Items[1].Path != "z/blocked.txt" || remaining.Items[1].Action != "restored" {
		t.Fatalf("preview after partial failure = %+v, want only z/blocked.txt actionable", remaining)
	}
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "z"), 0o755); err != nil {
		t.Fatal(err)
	}
	ready := readCheckpointPreview(t, ts.URL, id)
	if len(ready.Items) != 2 || ready.Items[0].Action != "" || ready.Items[1].Path != "z/blocked.txt" || ready.Items[1].Action != "restored" {
		t.Fatalf("preview after removing obstruction = %+v, want only z/blocked.txt actionable", ready)
	}
	retried, result := postRestore(ready.Revision)
	if retried.StatusCode != http.StatusOK {
		t.Fatalf("explicit recovery restore status = %d, body=%s; want 200", retried.StatusCode, result)
	}
	var counts map[string]int
	if err := json.Unmarshal(result, &counts); err != nil || counts["restored"] != 1 || counts["deleted"] != 0 {
		t.Fatalf("explicit recovery result = %s, counts=%v, err=%v; want restored=1 deleted=0", result, counts, err)
	}
	if got, err := os.ReadFile(filepath.Join(root, "z", "blocked.txt")); err != nil || string(got) != "z original" {
		t.Fatalf("recovered file = %q, err=%v; want original content", got, err)
	}
	final := readCheckpointPreview(t, ts.URL, id)
	for _, item := range final.Items {
		if item.Action != "" {
			t.Fatalf("preview after recovery = %+v, want no actionable changes", final)
		}
	}
}

func TestRevertRejectsActiveSessionRun(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	root := t.TempDir()
	id, err := s.st.CreateSession(ctx, "active revert", root, "")
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "a.txt")
	if err := os.WriteFile(target, []byte("current"), 0o644); err != nil {
		t.Fatal(err)
	}
	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	if err := cp.Save(ctx, id, "a.txt", true, []byte("original")); err != nil {
		t.Fatal(err)
	}

	unlockRun, ok := s.lockSessionRun(id)
	if !ok {
		t.Fatal("could not acquire synthetic active-run lock")
	}
	defer unlockRun()
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	preview := readCheckpointPreview(t, ts.URL, id)
	body, err := json.Marshal(map[string]string{"expectedRevision": preview.Revision})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Post(ts.URL+"/api/v1/sessions/"+id+"/revert", "application/json", strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("active-run revert status = %d, want 409", resp.StatusCode)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "current" {
		t.Fatalf("active-run revert changed file: %q, err=%v", got, err)
	}
}

func TestRevertRejectsSessionWithoutRecordedWorkspace(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.st.CreateSession(ctx, "t", "", "")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	if err := cp.Save(ctx, id, "a.txt", true, []byte("original")); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	resp, err := http.Post(ts.URL+"/api/v1/sessions/"+id+"/revert", "application/json",
		strings.NewReader(`{"cwd":`+jsonString(root)+`}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("unbound session revert status = %d, want 409", resp.StatusCode)
	}
	got, err := os.ReadFile(filepath.Join(root, "a.txt"))
	if err != nil || string(got) != "keep" {
		t.Fatalf("file = %q, err = %v, want unchanged", got, err)
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

type checkpointPreviewResponse struct {
	Items []struct {
		Path    string `json:"path"`
		Existed bool   `json:"existed"`
		Action  string `json:"action"`
	} `json:"items"`
	Revision string `json:"revision"`
}

func readCheckpointPreview(t *testing.T, baseURL, sessionID string) checkpointPreviewResponse {
	t.Helper()
	resp, err := http.Get(baseURL + "/api/v1/sessions/" + sessionID + "/checkpoints")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("checkpoint preview status = %d", resp.StatusCode)
	}
	var result checkpointPreviewResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if result.Revision == "" {
		t.Fatal("checkpoint preview returned no revision")
	}
	return result
}
