package toolsconf

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPCallEscapesTemplates(t *testing.T) {
	var (
		gotQuery string
		gotBody  string
		gotAuth  string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query().Get("q")
		gotAuth = r.Header.Get("Authorization")
		data, _ := io.ReadAll(r.Body)
		gotBody = string(data)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	call := HTTPCall{
		Method:       http.MethodPost,
		URL:          srv.URL + "/lookup",
		Body:         `{"text":"{{text}}"}`,
		Query:        map[string]string{"q": "{{q}}"},
		Headers:      map[string]string{"Authorization": "Bearer {{token}}"},
		AllowPrivate: true,
	}
	req, err := call.Request(context.Background(), map[string]string{
		"q":     "a b&c",
		"text":  "he said \"hi\"\nbye",
		"token": "abc+/=",
	})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	resp.Body.Close()
	if gotQuery != "a b&c" {
		t.Errorf("query = %q, want a b&c", gotQuery)
	}
	if gotAuth != "Bearer abc+/=" {
		t.Errorf("Authorization = %q, want raw token", gotAuth)
	}
	var body struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(gotBody), &body); err != nil {
		t.Fatalf("body is not valid JSON: %v (%q)", err, gotBody)
	}
	if body.Text != "he said \"hi\"\nbye" {
		t.Errorf("body text = %q", body.Text)
	}
	if !strings.Contains(gotBody, `\"hi\"`) || !strings.Contains(gotBody, `\n`) {
		t.Errorf("body was not JSON-escaped: %q", gotBody)
	}
}

func TestHTTPCallMissingValue(t *testing.T) {
	call := HTTPCall{URL: "https://example.com/{{id}}"}
	if _, err := call.Request(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "missing value") {
		t.Fatalf("err = %v, want missing value", err)
	}
}

func TestHTTPCallDomainGuard(t *testing.T) {
	call := HTTPCall{
		URL:          "https://api.example.com/x",
		AllowDomains: []string{"other.example"},
		AllowPrivate: true,
	}
	if _, err := call.Request(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "allowDomains") {
		t.Fatalf("err = %v, want allowDomains rejection", err)
	}
}
