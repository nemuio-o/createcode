package main

import (
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
)

func TestBrowserModeEnablesNativeRecoveryStorage(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("the native recovery store uses DPAPI and exists only on Windows")
	}
	t.Setenv("LOCALAPPDATA", t.TempDir())
	b := newBridge("", "")
	configureRecoveryStorage(b)
	if b.drafts == nil {
		t.Fatal("browser verification mode must initialize the native recovery store")
	}
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9148/desktop-api/drafts?server=test&workspace=test", nil)
	req.Header.Set("Origin", "http://127.0.0.1:9148")
	res := httptest.NewRecorder()
	b.handler(http.NotFoundHandler()).ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("browser recovery endpoint status = %d, want 200", res.Code)
	}
}
func TestBrowserDevAddressUsesLoopbackOnly(t *testing.T) {
	cases := []struct {
		name       string
		configured string
		addr       string
		alias      string
		wantErr    bool
	}{
		{name: "default", addr: "127.0.0.1:9147", alias: "localhost:9147"},
		{name: "isolated port", configured: "127.0.0.1:9148", addr: "127.0.0.1:9148", alias: "localhost:9148"},
		{name: "external bind", configured: "0.0.0.0:9148", wantErr: true},
		{name: "hostname bind", configured: "localhost:9148", wantErr: true},
		{name: "invalid port", configured: "127.0.0.1:65536", wantErr: true},
		{name: "invalid address", configured: "127.0.0.1", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			addr, alias, err := browserDevAddress(tc.configured)
			if (err != nil) != tc.wantErr {
				t.Fatalf("browserDevAddress() error = %v, wantErr %v", err, tc.wantErr)
			}
			if err == nil && (addr != tc.addr || alias != tc.alias) {
				t.Fatalf("browserDevAddress() = (%q, %q), want (%q, %q)", addr, alias, tc.addr, tc.alias)
			}
		})
	}
}
