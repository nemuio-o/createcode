package tailnet

import (
	"testing"

	"tailscale.com/client/tailscale/apitype"
	"tailscale.com/tailcfg"
)

func TestIdentityFromWhoIs(t *testing.T) {
	tests := []struct {
		name    string
		resp    *apitype.WhoIsResponse
		want    Identity
		wantErr bool
	}{
		{
			name: "normal user",
			resp: &apitype.WhoIsResponse{
				Node:        &tailcfg.Node{Name: "laptop.tailnet.ts.net.", ComputedName: "laptop"},
				UserProfile: &tailcfg.UserProfile{LoginName: "alice@example.com", DisplayName: "Alice"},
			},
			want: Identity{
				LoginName:   "alice@example.com",
				DisplayName: "Alice",
				NodeName:    "laptop",
			},
		},
		{
			name: "falls back to Name without ComputedName",
			resp: &apitype.WhoIsResponse{
				Node:        &tailcfg.Node{Name: "box.tailnet.ts.net."},
				UserProfile: &tailcfg.UserProfile{LoginName: "bob@example.com"},
			},
			want: Identity{LoginName: "bob@example.com", NodeName: "box.tailnet.ts.net."},
		},
		{
			name: "tagged node",
			resp: &apitype.WhoIsResponse{
				Node:        &tailcfg.Node{Name: "build", Tags: []string{"tag:ci"}},
				UserProfile: &tailcfg.UserProfile{LoginName: "robot@example.com"},
			},
			want: Identity{LoginName: "robot@example.com", NodeName: "build", Tagged: true},
		},
		{
			name: "shared in node",
			resp: &apitype.WhoIsResponse{
				Node:        &tailcfg.Node{Name: "guest", Sharer: tailcfg.UserID(7)},
				UserProfile: &tailcfg.UserProfile{LoginName: "carol@example.com"},
			},
			want: Identity{LoginName: "carol@example.com", NodeName: "guest", SharedIn: true},
		},
		{
			name:    "nil response",
			resp:    nil,
			wantErr: true,
		},
		{
			name:    "nil node",
			resp:    &apitype.WhoIsResponse{UserProfile: &tailcfg.UserProfile{LoginName: "x"}},
			wantErr: true,
		},
		{
			name:    "nil user profile",
			resp:    &apitype.WhoIsResponse{Node: &tailcfg.Node{Name: "x"}},
			wantErr: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := identityFromWhoIs(tc.resp)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got identity %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("identity = %+v, want %+v", got, tc.want)
			}
		})
	}
}
