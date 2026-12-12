package sandbox

import (
	"strings"
	"testing"
)

func TestLinuxLimitSetupValues(t *testing.T) {
	cases := []struct {
		name       string
		profile    Profile
		wantWrap   bool
		wantASKB   string
		wantCPUSec string
	}{
		{name: "none"},
		{name: "memory", profile: Profile{MaxMemoryMB: 64}, wantWrap: true, wantASKB: "65536"},
		{
			name:       "memory and cpu",
			profile:    Profile{MaxMemoryMB: 128, MaxCPUPercent: 50, TimeoutSec: 10},
			wantWrap:   true,
			wantASKB:   "131072",
			wantCPUSec: "5",
		},
		{
			name:       "cpu rounded up",
			profile:    Profile{MaxCPUPercent: 50, TimeoutSec: 1},
			wantWrap:   true,
			wantCPUSec: "1",
		},
		{
			name:    "cpu without timeout is not applied",
			profile: Profile{MaxCPUPercent: 50},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env, wrapped := linuxLimitSetup(tc.profile)
			if wrapped != tc.wantWrap {
				t.Fatalf("wrapped = %v, want %v", wrapped, tc.wantWrap)
			}
			got := map[string]string{}
			for _, kv := range env {
				k, v, ok := strings.Cut(kv, "=")
				if ok {
					got[k] = v
				}
			}
			if got["SANDBOX_RLIMIT_AS_KB"] != tc.wantASKB {
				t.Fatalf("SANDBOX_RLIMIT_AS_KB = %q, want %q (%v)", got["SANDBOX_RLIMIT_AS_KB"], tc.wantASKB, env)
			}
			if got["SANDBOX_RLIMIT_CPU_SEC"] != tc.wantCPUSec {
				t.Fatalf("SANDBOX_RLIMIT_CPU_SEC = %q, want %q (%v)", got["SANDBOX_RLIMIT_CPU_SEC"], tc.wantCPUSec, env)
			}
		})
	}
}

func TestLinuxLimitScriptFailsClosed(t *testing.T) {
	if strings.Contains(linuxLimitScript, "|| true") {
		t.Fatalf("limit script swallows failures: %q", linuxLimitScript)
	}
	if strings.Contains(linuxLimitScript, "2>/dev/null") {
		t.Fatalf("limit script discards diagnostics: %q", linuxLimitScript)
	}
	if !strings.Contains(linuxLimitScript, "exit 125") {
		t.Fatalf("limit script is not fail-closed: %q", linuxLimitScript)
	}
	if !strings.Contains(linuxLimitScript, "ulimit -v") || !strings.Contains(linuxLimitScript, "ulimit -t") {
		t.Fatalf("limit script does not apply both limits: %q", linuxLimitScript)
	}
	if !strings.Contains(linuxLimitScript, `exec "$@"`) {
		t.Fatalf("limit script does not exec the command: %q", linuxLimitScript)
	}
}
