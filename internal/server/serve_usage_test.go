package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
)

func TestUsageEndpointsAddCostAndKeepCompatibility(t *testing.T) {
	home := isolateHomeDir(t)
	pricingPath := filepath.Join(home, ".createcode", "pricing.json")
	writeServeFile(t, pricingPath, `{"provider/model":{"input":0.15,"output":0.60}}`)
	t.Setenv("CREATECODE_PRICING", pricingPath)

	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.st.CreateSession(ctx, "costed", "/x", "provider/model")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.AddUsage(ctx, id, 1_000_000, 500_000); err != nil {
		t.Fatal(err)
	}
	if err := s.st.AddUsageUnknown(ctx, id); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	per := getJSON(t, ts.URL+"/api/v1/sessions/"+id+"/usage")
	if per["session"] != id || per["tokensIn"] != float64(1_000_000) || per["tokensOut"] != float64(500_000) {
		t.Fatalf("compat fields = %+v", per)
	}
	if per["unknown"] != float64(1) {
		t.Fatalf("unknown = %v, want 1", per["unknown"])
	}
	cost, ok := per["cost"].(float64)
	if !ok || cost < 0.45-1e-9 || cost > 0.45+1e-9 {
		t.Fatalf("cost = %v, want 0.45", per["cost"])
	}
	if source, _ := per["pricing_source"].(string); !strings.Contains(source, "pricing.json") {
		t.Fatalf("pricing_source = %v", per["pricing_source"])
	}

	global := getJSON(t, ts.URL+"/api/v1/usage?since=7d")
	if global["sessions"] != float64(1) || global["totalIn"] != float64(1_000_000) || global["totalOut"] != float64(500_000) {
		t.Fatalf("global usage = %+v", global)
	}
	if global["runs"] != float64(0) {
		// No ledger run was created for this synthetic usage.
		t.Fatalf("runs = %v, want 0", global["runs"])
	}
}

func TestUsageEndpointBrokenPricingIsNullCost(t *testing.T) {
	home := isolateHomeDir(t)
	pricingPath := filepath.Join(home, ".createcode", "pricing.json")
	writeServeFile(t, pricingPath, `not json`)
	t.Setenv("CREATECODE_PRICING", pricingPath)

	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.st.CreateSession(ctx, "unpriced", "/x", "provider/model")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.AddUsage(ctx, id, 10, 20); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	per := getJSON(t, ts.URL+"/api/v1/sessions/"+id+"/usage")
	if per["cost"] != nil {
		t.Fatalf("cost = %v, want null", per["cost"])
	}
	if per["pricing_error"] == nil || per["pricing_error"] == "" {
		t.Fatalf("pricing_error missing: %+v", per)
	}
	unknownPricing, ok := per["unknown_pricing"].([]any)
	if !ok || len(unknownPricing) != 1 || unknownPricing[0] != "provider/model" {
		t.Fatalf("unknown_pricing = %v", per["unknown_pricing"])
	}
}

func TestUsageEndpointScopesTemporarySessionsToOwner(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "disposable-admin"
	for _, subject := range []string{"owner-a", "owner-b", "reader"} {
		if err := s.st.SeedAPIToken(t.Context(), subject, "read", hashToken(subject+"-token")); err != nil {
			t.Fatal(err)
		}
	}
	privateA, err := s.st.CreateTemporarySession(t.Context(), "op-a", "request-a", t.TempDir(), "private-a", "model", "owner-a")
	if err != nil {
		t.Fatal(err)
	}
	privateB, err := s.st.CreateTemporarySession(t.Context(), "op-b", "request-b", t.TempDir(), "private-b", "model", "owner-b")
	if err != nil {
		t.Fatal(err)
	}
	sharedID, err := s.st.CreateSession(t.Context(), "shared", "", "model")
	if err != nil {
		t.Fatal(err)
	}
	for _, usage := range []struct {
		id      string
		in, out int
		content string
	}{
		{privateA.ID, 1000, 2000, "owner-a-message"},
		{privateB.ID, 3000, 4000, "owner-b-message"},
		{sharedID, 10, 20, "shared-message"},
	} {
		if err := s.st.AddUsage(t.Context(), usage.id, usage.in, usage.out); err != nil {
			t.Fatal(err)
		}
		if err := s.st.AppendMessages(t.Context(), usage.id, []provider.Message{{Role: provider.RoleUser, Content: usage.content}}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.ledger.AdmitRun(t.Context(), usage.id, "usage scope fixture", "ask", "", "", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	request := func(token, path string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			t.Fatal(readErr)
		}
		return resp.StatusCode, body
	}
	decodeReport := func(token, path string) (map[string]any, []byte) {
		t.Helper()
		status, body := request(token, path)
		var report map[string]any
		if err := json.Unmarshal(body, &report); err != nil {
			t.Fatalf("decode %s response (status %d): %v", path, status, err)
		}
		if status != http.StatusOK {
			t.Fatalf("GET %s = %d: %s", path, status, body)
		}
		return report, body
	}
	assertScopedReport := func(token string, own, foreign sessionUsageFixture) {
		t.Helper()
		perSessionPath := "/api/v1/sessions/" + own.id + "/usage"
		perSessionStatus, perSessionBody := request(token, perSessionPath)
		if perSessionStatus != http.StatusOK || !strings.Contains(string(perSessionBody), `"tokensIn":`+strconv.Itoa(own.in)) {
			t.Errorf("owner per-session usage %s = %d body=%s", own.id, perSessionStatus, perSessionBody)
		}
		foreignPerSessionPath := "/api/v1/sessions/" + foreign.id + "/usage"
		foreignPerSessionStatus, foreignPerSessionBody := request(token, foreignPerSessionPath)
		if foreignPerSessionStatus != http.StatusNotFound || strings.Contains(string(foreignPerSessionBody), strconv.Itoa(foreign.in)) {
			t.Errorf("foreign per-session usage %s = %d body=%s, want 404 without totals", foreign.id, foreignPerSessionStatus, foreignPerSessionBody)
		}
		path := "/api/v1/usage?session=" + url.QueryEscape(own.id)
		status, body := request(token, path)
		if status != http.StatusOK || !strings.Contains(string(body), `"tokensIn":`+strconv.Itoa(own.in)) || strings.Contains(string(body), strconv.Itoa(foreign.in)) {
			t.Errorf("owner usage %s = %d body=%s", own.id, status, body)
		}
		foreignPath := "/api/v1/usage?session=" + url.QueryEscape(foreign.id)
		foreignStatus, foreignBody := request(token, foreignPath)
		if foreignStatus != http.StatusNotFound || strings.Contains(string(foreignBody), strconv.Itoa(foreign.in)) {
			t.Errorf("foreign usage %s = %d body=%s, want 404 without totals", foreign.id, foreignStatus, foreignBody)
		}
	}
	assertScopedReport("owner-a-token", sessionUsageFixture{privateA.ID, 1000, 2000}, sessionUsageFixture{privateB.ID, 3000, 4000})
	assertScopedReport("owner-b-token", sessionUsageFixture{privateB.ID, 3000, 4000}, sessionUsageFixture{privateA.ID, 1000, 2000})

	for _, tc := range []struct {
		token string
		in    float64
		out   float64
		sess  float64
		msg   float64
		runs  float64
	}{
		{"owner-a-token", 1010, 2020, 2, 2, 2},
		{"owner-b-token", 3010, 4020, 2, 2, 2},
		{"reader-token", 10, 20, 1, 1, 1},
		{"disposable-admin", 4010, 6020, 3, 3, 3},
	} {
		report, body := decodeReport(tc.token, "/api/v1/usage")
		if report["totalIn"] != tc.in || report["totalOut"] != tc.out || report["sessions"] != tc.sess || report["messages"] != tc.msg || report["runs"] != tc.runs {
			t.Errorf("global usage for %s = %s; want in=%v out=%v sessions=%v messages=%v runs=%v", tc.token, string(body), tc.in, tc.out, tc.sess, tc.msg, tc.runs)
		}
	}
}

type sessionUsageFixture struct {
	id      string
	in, out int
}

func TestUsageDailyBucketShape(t *testing.T) {
	home := isolateHomeDir(t)
	pricingPath := filepath.Join(home, ".createcode", "pricing.json")
	writeServeFile(t, pricingPath, `{"provider/model":{"input":0.15,"output":0.60}}`)
	t.Setenv("CREATECODE_PRICING", pricingPath)

	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	id, err := s.st.CreateSession(ctx, "daily", "/x", "provider/model")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.AddUsage(ctx, id, 1_000_000, 500_000); err != nil {
		t.Fatal(err)
	}
	if err := s.st.AddUsageUnknown(ctx, id); err != nil {
		t.Fatal(err)
	}
	yesterday := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	if _, err := s.st.DB().Exec(
		`INSERT INTO usage_daily(day,session_id,model,input_tokens,output_tokens,unknown) VALUES(?,?,?,?,?,?)`,
		yesterday, id, "provider/model", 0, 0, 0); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	report := getJSON(t, ts.URL+"/api/v1/usage?bucket=day&days=3")
	if report["bucket"] != "day" {
		t.Fatalf("bucket = %v", report["bucket"])
	}
	if report["recording_since"] != yesterday {
		t.Fatalf("recording_since = %v, want %s", report["recording_since"], yesterday)
	}
	days, ok := report["days"].([]any)
	if !ok || len(days) != 2 {
		t.Fatalf("days = %v, want yesterday and today", report["days"])
	}
	first, ok := days[0].(map[string]any)
	if !ok || first["day"] != yesterday || first["input_tokens"] != float64(0) {
		t.Fatalf("first day = %v", days[0])
	}
	cost, ok := first["cost"].(float64)
	if !ok || cost != 0 {
		t.Fatalf("first day cost = %v, want 0", first["cost"])
	}
	today := time.Now().Format("2006-01-02")
	last, ok := days[1].(map[string]any)
	if !ok || last["day"] != today {
		t.Fatalf("last day = %v, want %s", days[1], today)
	}
	if last["input_tokens"] != float64(1_000_000) || last["output_tokens"] != float64(500_000) || last["unknown"] != float64(1) {
		t.Fatalf("today buckets = %v", last)
	}
	cost, ok = last["cost"].(float64)
	if !ok || cost < 0.45-1e-9 || cost > 0.45+1e-9 {
		t.Fatalf("today cost = %v, want 0.45", last["cost"])
	}
	if source, _ := last["pricing_source"].(string); !strings.Contains(source, "pricing.json") {
		t.Fatalf("pricing_source = %v", last["pricing_source"])
	}
}

func TestUsageDailyBucketValidation(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	for _, path := range []string{
		"/api/v1/usage?bucket=week",
		"/api/v1/usage?bucket=day&days=0",
		"/api/v1/usage?bucket=day&days=91",
		"/api/v1/usage?bucket=day&days=abc",
		"/api/v1/usage?bucket=day&session=abc",
	} {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("GET %s = %d, want 400", path, resp.StatusCode)
		}
	}

	report := getJSON(t, ts.URL+"/api/v1/usage?bucket=day")
	if report["bucket"] != "day" || report["recording_since"] != "" {
		t.Fatalf("default daily report = %v", report)
	}
	days, isList := report["days"].([]any)
	if !isList || len(days) != 0 {
		t.Fatalf("default days = %v, want empty", report["days"])
	}
}

// TestUsageDailyScopesTemporarySessionsToOwner checks that bucket=day applies
// the same owner scoping as the plain usage report.
func TestUsageDailyScopesTemporarySessionsToOwner(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "disposable-admin"
	for _, subject := range []string{"owner-a", "owner-b"} {
		if err := s.st.SeedAPIToken(t.Context(), subject, "read", hashToken(subject+"-token")); err != nil {
			t.Fatal(err)
		}
	}
	privateA, err := s.st.CreateTemporarySession(t.Context(), "op-a", "request-a", t.TempDir(), "private-a", "model", "owner-a")
	if err != nil {
		t.Fatal(err)
	}
	privateB, err := s.st.CreateTemporarySession(t.Context(), "op-b", "request-b", t.TempDir(), "private-b", "model", "owner-b")
	if err != nil {
		t.Fatal(err)
	}
	sharedID, err := s.st.CreateSession(t.Context(), "shared", "", "model")
	if err != nil {
		t.Fatal(err)
	}
	for _, usage := range []struct {
		id      string
		in, out int
	}{{privateA.ID, 1000, 2000}, {privateB.ID, 3000, 4000}, {sharedID, 10, 20}} {
		if err := s.st.AddUsage(t.Context(), usage.id, usage.in, usage.out); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	today := time.Now().Format("2006-01-02")
	tokensFor := func(token string) (int, int) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/usage?bucket=day&days=3", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			t.Fatalf("status %d: %s", resp.StatusCode, body)
		}
		var report struct {
			RecordingSince string `json:"recording_since"`
			Days           []struct {
				Day          string `json:"day"`
				InputTokens  int    `json:"input_tokens"`
				OutputTokens int    `json:"output_tokens"`
			} `json:"days"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&report); err != nil {
			t.Fatal(err)
		}
		if report.RecordingSince != today || len(report.Days) != 1 || report.Days[0].Day != today {
			t.Fatalf("report = %+v, want one day %s starting %s", report, today, today)
		}
		return report.Days[0].InputTokens, report.Days[0].OutputTokens
	}
	if in, out := tokensFor("owner-a-token"); in != 1010 || out != 2020 {
		t.Fatalf("owner-a daily = %d/%d, want own private plus shared 1010/2020", in, out)
	}
	if in, out := tokensFor("owner-b-token"); in != 3010 || out != 4020 {
		t.Fatalf("owner-b daily = %d/%d, want 3010/4020", in, out)
	}
	if in, out := tokensFor("disposable-admin"); in != 4010 || out != 6020 {
		t.Fatalf("admin daily = %d/%d, want everything 4010/6020", in, out)
	}
}
