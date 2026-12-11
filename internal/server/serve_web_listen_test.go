package server

import (
	"context"
	"errors"
	"testing"
)

func TestValidateTailnetHostname(t *testing.T) {
	cases := []struct {
		host    string
		wantErr bool
	}{
		{"createcode", false},
		{"dev-box-1", false},
		{"a", false},
		{"", true},
		{"-lead", true},
		{"trail-", true},
		{"Upper", true},
		{"under_score", true},
		{"dot.name", true},
		{stringOfLen(64), true},
		{stringOfLen(63), false},
	}
	for _, tc := range cases {
		err := validateTailnetHostname(tc.host)
		if tc.wantErr && err == nil {
			t.Errorf("hostname %q: expected error", tc.host)
		}
		if !tc.wantErr && err != nil {
			t.Errorf("hostname %q: unexpected error: %v", tc.host, err)
		}
	}
}

func stringOfLen(n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = 'a'
	}
	return string(b)
}

func TestResolveTailnetAllow(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		selfLogin string
		tagged    bool
		want      map[string]bool
		wantErr   bool
	}{
		{
			name:      "explicit list",
			raw:       "alice@example.com, bob@example.com",
			selfLogin: "self@example.com",
			want:      map[string]bool{"alice@example.com": true, "bob@example.com": true},
		},
		{
			name:      "defaults to self login",
			selfLogin: "self@example.com",
			want:      map[string]bool{"self@example.com": true},
		},
		{
			name:    "tagged without list fails",
			tagged:  true,
			wantErr: true,
		},
		{
			name:    "no self login fails",
			wantErr: true,
		},
		{
			name:   "tagged with list is allowed",
			raw:    "ci@example.com",
			tagged: true,
			want:   map[string]bool{"ci@example.com": true},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveTailnetAllow(tc.raw, tc.selfLogin, tc.tagged)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("allow = %v, want %v", got, tc.want)
			}
			for login := range tc.want {
				if !got[login] {
					t.Fatalf("allow missing %q: %v", login, got)
				}
			}
		})
	}
}

func TestShutdownGroupShutsDownEveryServer(t *testing.T) {
	first := &fakeShutdownServer{}
	second := &fakeShutdownServer{shutdownErr: errors.New("second stuck")}
	group := shutdownGroup{first, second}

	err := group.Shutdown(context.Background())
	if err == nil {
		t.Fatal("expected the joined shutdown error")
	}
	if first.shutdownCall.Load() != 1 || second.shutdownCall.Load() != 1 {
		t.Fatalf("shutdown calls = %d/%d, want 1/1", first.shutdownCall.Load(), second.shutdownCall.Load())
	}
	if err := group.Close(); err != nil {
		t.Fatalf("close group: %v", err)
	}
	if first.closeCall.Load() != 1 || second.closeCall.Load() != 1 {
		t.Fatalf("close calls = %d/%d, want 1/1", first.closeCall.Load(), second.closeCall.Load())
	}
}
