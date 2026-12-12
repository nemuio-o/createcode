package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHooksEndpointReturnsEmptyArrays(t *testing.T) {
	t.Setenv("CREATECODE_PLUGIN_ROOTS", "")
	t.Setenv("CREATECODE_SKILL_ROOTS", "")
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/hooks?cwd=" + dir)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"pre_tool", "post_tool", "pre_tool_hooks", "post_tool_hooks", "events", "warnings"} {
		if string(raw[key]) != "[]" {
			t.Fatalf("%s = %s, want []", key, raw[key])
		}
	}
}
