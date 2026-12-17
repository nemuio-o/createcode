package session

import (
	"context"
	"path/filepath"
	"testing"
)

func TestPinSessionModelsPinsOnlyPlainModels(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	t.Setenv("CREATECODE_SECRETS", filepath.Join(t.TempDir(), "secrets.json"))
	st, err := Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	plain, err := st.CreateSession(ctx, "plain", "", "my-model")
	if err != nil {
		t.Fatal(err)
	}
	ref, err := st.CreateSession(ctx, "ref", "", "other::model")
	if err != nil {
		t.Fatal(err)
	}
	empty, err := st.CreateSession(ctx, "empty", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.PinSessionModels(ctx, "deepseek"); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{plain: "deepseek::my-model", ref: "other::model", empty: ""} {
		sess, err := st.GetSession(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if sess.Model != want {
			t.Errorf("session %s model = %q, want %q", id, sess.Model, want)
		}
	}
}
