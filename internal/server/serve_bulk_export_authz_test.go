package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/session"
)

func TestBulkExportTwoSubjectPrivacyAcceptance(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "synthetic-bulk-server-token"
	for _, subject := range []string{"A", "B"} {
		if err := s.st.SeedAPIToken(t.Context(), subject, "read write", hashToken("synthetic-bulk-"+subject)); err != nil {
			t.Fatal(err)
		}
	}
	const adminToken = "synthetic-bulk-admin"
	if err := s.st.SeedAPIToken(t.Context(), "bulk-admin", "read write admin", hashToken(adminToken)); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	request := func(method, path, token, body, key string, want int) []byte {
		t.Helper()
		req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != want {
			t.Fatalf("%s %s status=%d want=%d", method, path, resp.StatusCode, want)
		}
		return data
	}

	fixtures := map[string]session.Session{}
	for _, subject := range []string{"A", "B"} {
		data := request("POST", "/api/v1/sessions", "synthetic-bulk-"+subject,
			`{"title":"private-title-`+subject+`","model":"fixture","workspaceType":"temporary"}`, "bulk-create-"+subject, 201)
		var sess session.Session
		if err := json.Unmarshal(data, &sess); err != nil {
			t.Fatal(err)
		}
		if sess.ID == "" || sess.CWD == "" {
			t.Fatal("missing temporary fixture identity")
		}
		sess.Title = "private-title-" + subject
		if err := s.st.SetTitle(t.Context(), sess.ID, sess.Title); err != nil {
			t.Fatal(err)
		}
		fixtures[subject] = sess
	}
	sharedID, err := s.st.CreateSession(t.Context(), "shared-title", t.TempDir(), "fixture")
	if err != nil {
		t.Fatal(err)
	}
	shared, err := s.st.GetSession(t.Context(), sharedID)
	if err != nil {
		t.Fatal(err)
	}
	fixtures["shared"] = *shared
	for name, sess := range fixtures {
		if err := s.st.AppendMessages(t.Context(), sess.ID, []provider.Message{{Role: provider.RoleUser, Content: "private-message-" + name}}); err != nil {
			t.Fatal(err)
		}
	}

	baseline, err := s.st.ExportAll(t.Context(), 1000, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if baseline.Total != 3 || len(baseline.Items) != 3 {
		t.Fatalf("fixture total=%d items=%d want=3", baseline.Total, len(baseline.Items))
	}
	wireData, err := json.Marshal(baseline)
	if err != nil {
		t.Fatal(err)
	}
	var wireBaseline session.ExportPage
	if err := json.Unmarshal(wireData, &wireBaseline); err != nil {
		t.Fatal(err)
	}
	expected := make(map[string]*session.Export, len(wireBaseline.Items))
	for _, item := range wireBaseline.Items {
		expected[item.Session.ID] = item
	}
	for name, sess := range fixtures {
		item := expected[sess.ID]
		if item == nil {
			t.Fatalf("missing %s fixture export", name)
		}
		if item.Session.CWD != sess.CWD || item.Session.Title != sess.Title || len(item.Messages) != 1 || item.Messages[0].Content != "private-message-"+name {
			t.Fatalf("%s fixture identity/title/message mismatch", name)
		}
	}

	checkExport := func(item *session.Export, name string) {
		t.Helper()
		if item == nil || !reflect.DeepEqual(item, expected[fixtures[name].ID]) {
			t.Fatalf("%s export differs from seeded session", name)
		}
	}
	assertBulkExport := func(token string, names []string, foreignMarkers []string, limit int) {
		t.Helper()
		seen := map[string]bool{}
		offset := 0
		snapshot := int64(0)
		pages := 0
		for {
			path := fmt.Sprintf("/api/v1/export?limit=%d&offset=%d", limit, offset)
			if offset > 0 {
				path += fmt.Sprintf("&snapshot=%d", snapshot)
			}
			data := request("GET", path, token, "", "", http.StatusOK)
			for _, marker := range foreignMarkers {
				if strings.Contains(string(data), marker) {
					t.Fatalf("foreign marker disclosed for %s limit=%d", token, limit)
				}
			}
			var page session.ExportPage
			if err := json.Unmarshal(data, &page); err != nil {
				t.Fatal(err)
			}
			if pages == 0 {
				snapshot = page.Snapshot
			}
			if page.Total != len(names) || page.Offset != offset || page.Limit != limit || page.Snapshot != snapshot || snapshot <= 0 {
				t.Fatalf("unexpected visible page metadata for %s limit=%d: %+v", token, limit, page)
			}
			wantItems := min(limit, len(names)-offset)
			if len(page.Items) != wantItems {
				t.Fatalf("page size=%d want=%d for %s limit=%d", len(page.Items), wantItems, token, limit)
			}
			for _, item := range page.Items {
				if item == nil || expected[item.Session.ID] == nil {
					t.Fatalf("unexpected visible export for %s limit=%d", token, limit)
				}
				checkExport(item, sessionName(fixtures, item.Session.ID))
				if seen[item.Session.ID] {
					t.Fatal("duplicate paged session")
				}
				seen[item.Session.ID] = true
			}
			pages++
			if page.Complete {
				if page.NextOffset != nil || len(seen) != len(names) {
					t.Fatalf("invalid completion metadata for %s limit=%d", token, limit)
				}
				break
			}
			if page.NextOffset == nil || *page.NextOffset != offset+len(page.Items) || pages > len(names) {
				t.Fatalf("invalid continuation for %s limit=%d", token, limit)
			}
			offset = *page.NextOffset
		}
		for _, name := range names {
			if !seen[fixtures[name].ID] {
				t.Fatalf("visible %s session missing for %s limit=%d", name, token, limit)
			}
		}
	}

	for _, token := range []string{"", "synthetic-invalid"} {
		for _, path := range []string{"/api/v1/export?limit=1000", "/api/v1/sessions/" + fixtures["A"].ID + "/export"} {
			data := request("GET", path, token, "", "", http.StatusUnauthorized)
			if strings.Contains(string(data), "private-") {
				t.Fatal("unauthenticated marker disclosure")
			}
		}
	}

	visible := map[string][]string{
		"A": {"A", "shared"},
		"B": {"B", "shared"},
	}
	for _, subject := range []string{"A", "B"} {
		token := "synthetic-bulk-" + subject
		foreign := "B"
		if subject == "B" {
			foreign = "A"
		}
		for _, name := range visible[subject] {
			data := request("GET", "/api/v1/sessions/"+fixtures[name].ID+"/export", token, "", "", http.StatusOK)
			var item session.Export
			if err := json.Unmarshal(data, &item); err != nil {
				t.Fatal(err)
			}
			checkExport(&item, name)
		}
		denied := request("GET", "/api/v1/sessions/"+fixtures[foreign].ID+"/export", token, "", "", http.StatusNotFound)
		for _, marker := range []string{fixtures[foreign].CWD, fixtures[foreign].Title, "private-message-" + foreign} {
			if strings.Contains(string(denied), marker) {
				t.Fatal("foreign per-session denial disclosed marker")
			}
		}
		foreignMarkers := []string{fixtures[foreign].ID, fixtures[foreign].CWD, fixtures[foreign].Title, "private-message-" + foreign}
		for _, limit := range []int{1000, 1} {
			assertBulkExport(token, visible[subject], foreignMarkers, limit)
		}
		t.Logf("subject=%s: only own/shared exports returned for full and limit=1 paging; foreign markers absent", subject)
	}

	t.Log("admin full-export control")
	assertBulkExport(adminToken, []string{"A", "B", "shared"}, nil, 1000)

	after, err := s.st.ExportAll(t.Context(), 1000, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(baseline, after) {
		t.Fatal("GETs changed fixture export data or revision")
	}
	t.Log("authentication=401; own/shared per-session=200; foreign per-session=404; admin sees all; fixture export unchanged after GETs")
}

func sessionName(fixtures map[string]session.Session, id string) string {
	for name, sess := range fixtures {
		if sess.ID == id {
			return name
		}
	}
	return ""
}
