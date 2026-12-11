package session

import (
	"context"
	"path/filepath"
	"testing"
)

func TestAPITokenSeedLookupRevoke(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	if err := st.SeedAPIToken(ctx, "reader", "read", "hash1"); err != nil {
		t.Fatal(err)
	}
	subject, scopes, ok, err := st.LookupAPIToken(ctx, "hash1")
	if err != nil || !ok || subject != "reader" || scopes != "read" {
		t.Fatalf("lookup = %q/%q/%v, err = %v", subject, scopes, ok, err)
	}

	// Re-seeding the same subject rotates the secret and scopes.
	if err := st.SeedAPIToken(ctx, "reader", "read write", "hash2"); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, _ := st.LookupAPIToken(ctx, "hash1"); ok {
		t.Fatal("old secret still resolves after rotation")
	}
	subject, scopes, ok, err = st.LookupAPIToken(ctx, "hash2")
	if err != nil || !ok || subject != "reader" || scopes != "read write" {
		t.Fatalf("rotated lookup = %q/%q/%v, err = %v", subject, scopes, ok, err)
	}

	// Rotation also clears a previous revocation.
	if err := st.RevokeAPIToken(ctx, "reader"); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, _ := st.LookupAPIToken(ctx, "hash2"); ok {
		t.Fatal("revoked token still resolves")
	}
	if err := st.SeedAPIToken(ctx, "reader", "read", "hash3"); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, err := st.LookupAPIToken(ctx, "hash3"); err != nil || !ok {
		t.Fatalf("re-seed after revoke = ok:%v err:%v", ok, err)
	}
}
