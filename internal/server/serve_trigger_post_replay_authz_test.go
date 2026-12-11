package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/trigger"
)

func TestTriggerPostReplayAuthorization(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "disposable-admin"
	for _, subject := range []string{"owner", "other"} {
		if err := s.st.SeedAPIToken(t.Context(), subject, "read write", hashToken(subject+"-fixture")); err != nil {
			t.Fatal(err)
		}
	}
	owner, err := s.st.CreateTemporarySession(t.Context(), "owner", "fixture", t.TempDir(), "test", "model", "owner")
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.st.CreateTemporarySession(t.Context(), "other", "fixture", t.TempDir(), "test", "model", "other")
	if err != nil {
		t.Fatal(err)
	}
	ordinary := t.TempDir()
	roots := []string{owner.CWD, other.CWD, ordinary}
	read := func(root string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, ".createcode", "triggers.json"))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for _, root := range roots {
		if err := trigger.Save(root, trigger.Config{Triggers: []trigger.Trigger{{Name: "original", Glob: "*.fixture", Prompt: "inert-original"}}}); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	const body = `{"triggers":[{"name":"private-response-marker","glob":"*.fixture","prompt":"inert-private-prompt"}]}`
	var privateResponse []byte
	request := func(name, subject, session, key, requested string, status int, replay, mutation bool) {
		t.Helper()
		before := map[string][]byte{}
		for _, root := range roots {
			before[root] = read(root)
		}
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/triggers?cwd="+url.QueryEscape(requested)+"&sessionID="+url.QueryEscape(session), strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if subject != "" {
			req.Header.Set("Authorization", "Bearer "+subject+"-fixture")
		}
		req.Header.Set("Idempotency-Key", key)
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != status || (resp.Header.Get("Idempotent-Replay") == "true") != replay {
			t.Errorf("%s: status=%d replay=%q body=%s", name, resp.StatusCode, resp.Header.Get("Idempotent-Replay"), data)
		}
		if status >= 400 && (strings.Contains(string(data), "private-response-marker") || strings.Contains(string(data), "inert-private-prompt") || strings.Contains(string(data), owner.CWD)) {
			t.Errorf("%s: protected response disclosed: %s", name, data)
		}
		if status == 200 && !strings.Contains(string(data), "private-response-marker") {
			t.Errorf("%s: missing response: %s", name, data)
		}
		if status == 200 && key == "private" {
			if privateResponse == nil {
				privateResponse = append([]byte(nil), data...)
			} else if !bytes.Equal(privateResponse, data) {
				t.Errorf("%s: owner replay response changed", name)
			}
		}
		process, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		for _, root := range roots {
			if (!mutation || root != process) && !bytes.Equal(before[root], read(root)) {
				t.Errorf("%s: changed fixture %q", name, root)
			}
		}
	}
	// A session-bound POST only accepts the session's own workspace as cwd: the
	// confirming cwd seeds and replays, while a foreign cwd is now a 409.
	t.Chdir(owner.CWD)
	request("seed", "owner", owner.ID, "private", owner.CWD, 200, false, true)
	request("owner-replay", "owner", owner.ID, "private", owner.CWD, 200, true, false)
	request("owner-redirect", "owner", owner.ID, "private", ordinary, 409, false, false)
	request("foreign", "other", owner.ID, "private", owner.CWD, 403, false, false)
	request("foreign-redirect", "other", owner.ID, "private", ordinary, 409, false, false)
	// No session plus any cwd is 400 "session required"; an unknown session is 404.
	request("missing", "owner", "", "private", owner.CWD, 400, false, false)
	request("wrong", "owner", "wrong", "private", owner.CWD, 404, false, false)
	request("other-session", "other", other.ID, "private", owner.CWD, 409, false, false)
	request("unauthenticated", "", owner.ID, "private", owner.CWD, 401, false, false)
	request("invalid-token", "invalid", owner.ID, "private", owner.CWD, 401, false, false)
	// With a session the process cwd is irrelevant: only the cwd that confirms
	// the session workspace is accepted.
	t.Chdir(ordinary)
	request("changed-cwd-foreign", "other", owner.ID, "private", owner.CWD, 403, false, false)
	request("changed-cwd-missing", "other", "", "private", owner.CWD, 400, false, false)
	request("changed-cwd-wrong", "owner", "wrong", "private", owner.CWD, 404, false, false)
	request("changed-cwd-owner", "owner", owner.ID, "private", owner.CWD, 200, true, false)
	// Without a session the process workspace is the only target: a supplied cwd
	// is rejected, while the plain write and its replay still succeed.
	request("ordinary-redirect-seed", "other", "", "ordinary", owner.CWD, 400, false, false)
	request("ordinary-redirect-replay", "owner", "", "ordinary", owner.CWD, 400, false, false)
	request("ordinary-seed", "other", "", "ordinary", "", 200, false, true)
	request("ordinary-replay", "other", "", "ordinary", "", 200, true, false)
	// The Idempotency-Key cache is scoped per caller: another subject that
	// reuses the key runs its own request instead of receiving the replay.
	request("ordinary-other-caller", "owner", "", "ordinary", "", 200, false, true)
	t.Chdir(other.CWD)
	request("different-private-cwd", "other", other.ID, "private", ordinary, 409, false, false)
	// Unverifiable legacy responses and pending records must not be deleted or
	// executed; a no-session cwd is rejected before the record is read.
	t.Chdir(ordinary)
	scope := "POST /api/v1/triggers|" + hashToken(s.token) + "|" + hashIdempotencyIdentity("subject:other")
	sum := sha256.Sum256([]byte(body))
	for _, key := range []string{"legacy", "pending"} {
		now := time.Now().UnixMilli()
		if claimed, err := s.ledger.IdemClaim(t.Context(), scope, key, hex.EncodeToString(sum[:]), now); err != nil || !claimed {
			t.Fatalf("claim: %v %v", claimed, err)
		}
		if key == "legacy" {
			if err := s.ledger.IdemComplete(t.Context(), scope, key, 200, `{"items":[{"name":"private-response-marker"}]}`); err != nil {
				t.Fatal(err)
			}
		}
		before, err := s.ledger.IdemGet(t.Context(), scope, key, now)
		if err != nil || before == nil {
			t.Fatalf("record before: %v", err)
		}
		request(key, "other", "", key, owner.CWD, 400, false, false)
		after, err := s.ledger.IdemGet(t.Context(), scope, key, now)
		if err != nil || after == nil {
			t.Fatalf("record after: %v", err)
		}
		if *before != *after {
			t.Errorf("%s: recovery record changed", key)
		}
	}
}
