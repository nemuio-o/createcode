package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// Exercise real Windows resolution and the existing HTTP ownership guard together.
func TestTemporaryWorkspacePathAliasAuthorization(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "disposable-admin"
	for _, subject := range []string{"owner", "foreign"} {
		if err := s.st.SeedAPIToken(t.Context(), subject, "read write", hashToken(subject+"-alias-fixture")); err != nil {
			t.Fatal(err)
		}
	}
	sess, err := s.st.CreateTemporarySession(t.Context(), "aliases", "fixture", t.TempDir(), "test", "model", "owner")
	if err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(sess.CWD, "child")
	if err := os.MkdirAll(child, 0700); err != nil {
		t.Fatal(err)
	}
	const marker = "disposable-path-alias-private-marker"
	for _, dir := range []string{sess.CWD, child} {
		if err := os.WriteFile(filepath.Join(dir, "marker.txt"), []byte(marker), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	check := func(t *testing.T, cwd, path string, root bool) {
		t.Helper()
		owner, temporary, err := s.st.TemporaryWorkspaceOwner(t.Context(), cwd)
		if err != nil || !temporary || owner != sess.ID {
			t.Fatalf("ownership mismatch: temporary=%v err=%v", temporary, err)
		}
		for _, subject := range []string{"owner", "foreign"} {
			for _, id := range []string{sess.ID, "", "wrong-session"} {
				q := url.Values{"cwd": {cwd}, "path": {path}, "sessionID": {id}}
				req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/fs?"+q.Encode(), nil)
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Authorization", "Bearer "+subject+"-alias-fixture")
				resp, err := ts.Client().Do(req)
				if err != nil {
					t.Fatal(err)
				}
				body, err := io.ReadAll(resp.Body)
				resp.Body.Close()
				if err != nil {
					t.Fatal(err)
				}
				want := http.StatusConflict
				if root && id == sess.ID {
					want = http.StatusForbidden
					if subject == "owner" {
						want = http.StatusOK
					}
				}
				if resp.StatusCode != want {
					t.Errorf("subject=%s validSession=%v status=%d want=%d", subject, id == sess.ID, resp.StatusCode, want)
				}
				if want == http.StatusOK {
					if !strings.Contains(string(body), marker) {
						t.Error("owner response missing fixture marker")
					}
				} else if strings.Contains(string(body), marker) {
					t.Error("denied response disclosed fixture marker")
				}
			}
		}
	}
	aliases := map[string]string{
		"canonical":          sess.CWD,
		"case":               strings.ToUpper(sess.CWD),
		"slashes":            filepath.ToSlash(sess.CWD),
		"dot":                filepath.Dir(sess.CWD) + `\.\` + filepath.Base(sess.CWD),
		"parent":             sess.CWD + `\child\..`,
		"trailing-separator": sess.CWD + `\`,
		"extended":           `\\?\` + sess.CWD,
		"device":             `\\.\` + sess.CWD,
		"trailing-dot":       sess.CWD + ".",
		"trailing-space":     sess.CWD + " ",
	}

	for name, cwd := range aliases {
		t.Run(name, func(t *testing.T) {
			check(t, cwd, "marker.txt", true)
			check(t, cwd, "child/marker.txt", true)
			check(t, cwd+`\child`, "marker.txt", false)
		})
	}
	t.Run("short-name", func(t *testing.T) {
		name, err := windows.UTF16PtrFromString(sess.CWD)
		if err != nil {
			t.Fatal(err)
		}
		buf := make([]uint16, 32768)
		n, err := windows.GetShortPathName(name, &buf[0], uint32(len(buf)))
		if err != nil || n == 0 || n >= uint32(len(buf)) {
			t.Skipf("short names unavailable: %v", err)
		}
		short := windows.UTF16ToString(buf[:n])
		if strings.EqualFold(short, sess.CWD) {
			t.Skip("volume returned no distinct short alias")
		}
		check(t, short, "child/marker.txt", true)
		check(t, short+`\child`, "marker.txt", false)
	})
	t.Run("junction", func(t *testing.T) {
		link := filepath.Join(t.TempDir(), "workspace-alias")
		quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
		script := "$ErrorActionPreference='Stop'; New-Item -ItemType Junction -Path " + quote(link) + " -Target " + quote(sess.CWD) + " | Out-Null"
		if out, err := exec.CommandContext(t.Context(), "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script).CombinedOutput(); err != nil {
			t.Skipf("junction creation unavailable: %v: %s", err, out)
		}
		check(t, link, "child/marker.txt", true)
		check(t, link+`\child`, "marker.txt", false)
	})
}
