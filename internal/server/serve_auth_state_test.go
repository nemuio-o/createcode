package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// An operator must be able to tell from any response whether the API is open.
func TestAuthStateHeaderReportsTokenState(t *testing.T) {
	for _, tc := range []struct {
		name  string
		token string
		want  string
	}{
		{"open", "", "none"},
		{"token", "secret", "token"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestServer(t, 1, time.Second)
			s.token = tc.token
			ts := httptest.NewServer(s.handler())
			defer ts.Close()
			resp, err := http.Get(ts.URL + "/health")
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if got := resp.Header.Get("x-createcode-auth"); got != tc.want {
				t.Fatalf("x-createcode-auth = %q, want %q", got, tc.want)
			}
		})
	}
}
