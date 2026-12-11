package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTestResultsEndpointReadsSelectedJUnitFiles(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	root := t.TempDir()
	first := `<testsuite name="unit" timestamp="2026-11-02T09:00:00Z"><testcase name="ok"/><testcase name="bad"><failure message="assertion"/></testcase></testsuite>`
	second := `<testsuite name="unit" timestamp="2026-11-02T10:00:00Z"><testcase name="ok"/><testcase name="skip"><skipped/></testcase></testsuite>`
	for name, body := range map[string]string{"results/run-1.xml": first, "results/run-2.xml": second} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	query := url.Values{"cwd": {root}, "path": {"results/run-1.xml", "results/run-2.xml"}}
	resp, err := http.Get(ts.URL + "/api/v1/test-results?" + query.Encode())
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET test results = %d", resp.StatusCode)
	}
	var got struct {
		Items []struct {
			Path    string                                       `json:"path"`
			ID      string                                       `json:"id"`
			Name    string                                       `json:"name"`
			HasTime bool                                         `json:"hasTimestamp"`
			Totals  struct{ Total, Passed, Failed, Skipped int } `json:"totals"`
			Suites  []struct {
				Name  string `json:"name"`
				Cases []struct {
					Name    string `json:"name"`
					Status  string `json:"status"`
					Message string `json:"message"`
				} `json:"cases"`
			} `json:"suites"`
		} `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 2 || got.Items[0].Path != "results/run-1.xml" || got.Items[1].Path != "results/run-2.xml" || got.Items[0].Name != "unit" || got.Items[0].Totals.Total != 2 || got.Items[0].Totals.Failed != 1 || !got.Items[0].HasTime {
		t.Fatalf("first report = %+v", got.Items)
	}
	if got.Items[0].Suites[0].Cases[1].Status != "failed" || got.Items[0].Suites[0].Cases[1].Message != "assertion" {
		t.Fatalf("failed case = %+v", got.Items[0].Suites[0].Cases)
	}
	if got.Items[1].Totals.Total != 2 || got.Items[1].Totals.Passed != 1 || got.Items[1].Totals.Skipped != 1 {
		t.Fatalf("second report totals = %+v", got.Items[1].Totals)
	}
	if got.Items[0].ID == got.Items[1].ID {
		t.Fatal("different report contents received the same artifact ID")
	}
}

func TestTestResultsEndpointRejectsUnsafeOrInvalidInputs(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "bad.xml"), []byte(`<not-junit/>`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "good.xml"), []byte(`<testsuite name="s"><testcase name="x"/></testsuite>`), 0o600); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	for _, tc := range []struct {
		name  string
		paths []string
		want  int
	}{
		{name: "missing path", want: http.StatusBadRequest},
		{name: "traversal", paths: []string{"../secret.xml"}, want: http.StatusBadRequest},
		{name: "malformed JUnit", paths: []string{"bad.xml"}, want: http.StatusUnprocessableEntity},
		{name: "duplicate path", paths: []string{"good.xml", "good.xml"}, want: http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			query := url.Values{"cwd": {root}}
			for _, path := range tc.paths {
				query.Add("path", path)
			}
			resp, err := http.Get(ts.URL + "/api/v1/test-results?" + query.Encode())
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != tc.want {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.want)
			}
		})
	}
	tooMany := url.Values{"cwd": {root}}
	for i := 0; i <= maxTestReportFiles; i++ {
		tooMany.Add("path", fmt.Sprintf("missing-%d.xml", i))
	}
	resp, err := http.Get(ts.URL + "/api/v1/test-results?" + tooMany.Encode())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("too many paths = %d, want 400", resp.StatusCode)
	}
}

func TestTestResultsEndpointEnforcesTemporaryWorkspaceOwnership(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	root := filepath.Join(t.TempDir(), "managed")
	owner, err := s.st.CreateTemporarySession(t.Context(), "test-report-owner", "request", root, "owner", "model", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(owner.CWD, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(owner.CWD, "junit.xml"), []byte(`<testsuite name="s"><testcase name="x"/></testsuite>`), 0o600); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	query := url.Values{"cwd": {owner.CWD}, "path": {"junit.xml"}}
	resp, err := http.Get(ts.URL + "/api/v1/test-results?" + query.Encode())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("missing temporary-session owner = %d, want 409", resp.StatusCode)
	}
	query.Set("sessionID", owner.ID)
	resp, err = http.Get(ts.URL + "/api/v1/test-results?" + query.Encode())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("owner report read = %d, want 200", resp.StatusCode)
	}
}

func TestTestResultsEndpointRejectsSymlinkEscape(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	root, outside := t.TempDir(), t.TempDir()
	secret := []byte(`<testsuite name="private"><testcase name="private-case"/></testsuite>`)
	if err := os.WriteFile(filepath.Join(outside, "junit.xml"), secret, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "junit.xml"), filepath.Join(root, "junit.xml")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	query := url.Values{"cwd": {root}, "path": {"junit.xml"}}
	resp, err := http.Get(ts.URL + "/api/v1/test-results?" + query.Encode())
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound || strings.Contains(string(body), "private-case") {
		t.Fatalf("symlink escape response = %d %s", resp.StatusCode, body)
	}
}
