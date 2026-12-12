package session

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"path/filepath"
	"testing"
)

func testPushKeys(t *testing.T) (string, string) {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	if _, err := rand.Read(auth); err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()), base64.RawURLEncoding.EncodeToString(auth)
}

func TestPushSubscriptionLifecycle(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "push.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	p256dh, auth := testPushKeys(t)
	id, existed, err := st.UpsertPushSubscription(ctx, PushSubscription{
		Endpoint: "https://fcm.googleapis.com/fcm/send/abc",
		P256DH:   p256dh,
		Auth:     auth,
		Origin:   "https://example.test",
		Label:    "phone",
	})
	if err != nil {
		t.Fatal(err)
	}
	if existed || id == "" {
		t.Fatalf("first upsert = %q, %v", id, existed)
	}
	sameID, existed, err := st.UpsertPushSubscription(ctx, PushSubscription{
		Endpoint: "https://fcm.googleapis.com/fcm/send/abc",
		P256DH:   p256dh,
		Auth:     auth,
		Origin:   "https://example.test",
		Label:    "phone 2",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !existed || sameID != id {
		t.Fatalf("second upsert = %q, %v; want %q, true", sameID, existed, id)
	}

	list, err := st.ListPushSubscriptions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Label != "phone 2" {
		t.Fatalf("list = %+v", list)
	}

	if err := st.MarkPushResult(ctx, id, true, 1234); err != nil {
		t.Fatal(err)
	}
	list, err = st.ListPushSubscriptions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if list[0].LastSuccessAt != 1234 || list[0].Failures != 0 {
		t.Fatalf("after success = %+v", list[0])
	}

	deleted, err := st.DeletePushSubscription(ctx, id)
	if err != nil || !deleted {
		t.Fatalf("delete = %v, %v", deleted, err)
	}
	deleted, err = st.DeletePushSubscription(ctx, id)
	if err != nil || deleted {
		t.Fatalf("second delete = %v, %v", deleted, err)
	}
}

func TestPushSubscriptionDeletesAfterFiveFailures(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "push.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	p256dh, auth := testPushKeys(t)
	id, _, err := st.UpsertPushSubscription(ctx, PushSubscription{
		Endpoint: "https://web.push.apple.com/abc", P256DH: p256dh, Auth: auth, Origin: "https://example.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		if err := st.MarkPushResult(ctx, id, false, 0); err != nil {
			t.Fatal(err)
		}
	}
	list, err := st.ListPushSubscriptions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Failures != 4 {
		t.Fatalf("after 4 failures = %+v", list)
	}
	if err := st.MarkPushResult(ctx, id, false, 0); err != nil {
		t.Fatal(err)
	}
	list, err = st.ListPushSubscriptions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("subscription survived five failures: %+v", list)
	}
}

func TestPushSubscriptionLimit(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "push.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	p256dh, auth := testPushKeys(t)
	for i := 0; i < MaxPushSubscriptions; i++ {
		_, _, err := st.UpsertPushSubscription(ctx, PushSubscription{
			Endpoint: "https://fcm.googleapis.com/fcm/send/" + string(rune('a'+i)),
			P256DH:   p256dh, Auth: auth, Origin: "https://example.test",
		})
		if err != nil {
			t.Fatalf("subscription %d: %v", i, err)
		}
	}
	_, _, err = st.UpsertPushSubscription(ctx, PushSubscription{
		Endpoint: "https://fcm.googleapis.com/fcm/send/overflow", P256DH: p256dh, Auth: auth, Origin: "https://example.test",
	})
	if !errors.Is(err, ErrPushSubscriptionLimit) {
		t.Fatalf("limit error = %v", err)
	}
}
