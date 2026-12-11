package server

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/session"
	"github.com/nemuio-o/createcode/internal/webpush"
)

type uaTestKey struct {
	private *ecdh.PrivateKey
	p256dh  string
	auth    string
}

func newUATestKey(t *testing.T) uaTestKey {
	t.Helper()
	private, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	if _, err := rand.Read(auth); err != nil {
		t.Fatal(err)
	}
	return uaTestKey{
		private: private,
		p256dh:  base64.RawURLEncoding.EncodeToString(private.PublicKey().Bytes()),
		auth:    base64.RawURLEncoding.EncodeToString(auth),
	}
}

// decryptPushPayload decrypts an RFC 8291 body produced by webpush.Encrypt.
func decryptPushPayload(t *testing.T, body []byte, key uaTestKey) []byte {
	t.Helper()
	if len(body) < 21 {
		t.Fatal("push body is too short")
	}
	salt := body[:16]
	idLen := int(body[20])
	if len(body) < 21+idLen {
		t.Fatal("push body keyid is truncated")
	}
	keyID := body[21 : 21+idLen]
	ciphertext := body[21+idLen:]

	curve := ecdh.P256()
	asPublic, err := curve.NewPublicKey(keyID)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := key.private.ECDH(asPublic)
	if err != nil {
		t.Fatal(err)
	}
	auth, err := base64.RawURLEncoding.DecodeString(key.auth)
	if err != nil {
		t.Fatal(err)
	}
	info := append([]byte("WebPush: info\x00"), key.private.PublicKey().Bytes()...)
	info = append(info, keyID...)
	ikm, err := hkdf.Key(sha256.New, shared, auth, string(info), 32)
	if err != nil {
		t.Fatal(err)
	}
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		t.Fatal(err)
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	record, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		t.Fatalf("decrypt push payload: %v", err)
	}
	if len(record) == 0 || record[len(record)-1] != 0x02 {
		t.Fatal("push payload is missing the padding delimiter")
	}
	return record[:len(record)-1]
}

type pushCapture struct {
	headers http.Header
	body    []byte
}

func newFakePushServer(t *testing.T, status int) (*httptest.Server, <-chan pushCapture) {
	t.Helper()
	captured := make(chan pushCapture, 8)
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		captured <- pushCapture{headers: r.Header.Clone(), body: body}
		w.WriteHeader(status)
	}))
	t.Cleanup(ts.Close)
	return ts, captured
}

func configurePushTestServer(s *server, client *http.Client) {
	s.pushClient = client
	s.pushAllowHost = func(string) bool { return true }
	s.pushKeyLoad = func() (*webpush.VAPIDKeys, error) { return webpush.GenerateVAPID() }
	s.pushNow = func() time.Time { return time.Unix(1700000000, 0) }
}

func addPushSubscription(t *testing.T, s *server, endpoint, origin string, key uaTestKey) string {
	t.Helper()
	id, _, err := s.st.UpsertPushSubscription(context.Background(), session.PushSubscription{
		Endpoint: endpoint,
		P256DH:   key.p256dh,
		Auth:     key.auth,
		Origin:   origin,
		Label:    "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestPushEndpointsRequireAdmin(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	if err := s.st.SeedAPIToken(context.Background(), "reader", "read", hashToken("rt")); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	for _, target := range []string{"/api/v1/push/vapid-public-key", "/api/v1/push/subscriptions"} {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+target, nil)
		req.Header.Set("Authorization", "Bearer rt")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("GET %s with a read token = %d, want 403", target, resp.StatusCode)
		}
	}
}

func TestPushSubscribeListDelete(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	configurePushTestServer(s, nil)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	key := newUATestKey(t)
	body := fmt.Sprintf(`{"endpoint":"https://fcm.googleapis.com/fcm/send/abc","keys":{"p256dh":%q,"auth":%q},"label":"phone"}`,
		key.p256dh, key.auth)
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/push/subscriptions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer root")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated || created.ID == "" {
		t.Fatalf("subscribe = %d %+v, want 201", resp.StatusCode, created)
	}

	// Re-subscribing the same endpoint is 200 with the same id.
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/v1/push/subscriptions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer root")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var updated struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&updated)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || updated.ID != created.ID {
		t.Fatalf("re-subscribe = %d %+v, want 200 %q", resp.StatusCode, updated, created.ID)
	}

	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/api/v1/push/subscriptions", nil)
	req.Header.Set("Authorization", "Bearer root")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var listed struct {
		Items []struct {
			ID   string `json:"id"`
			Host string `json:"host"`
		} `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&listed); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(listed.Items) != 1 || listed.Items[0].Host != "fcm.googleapis.com" {
		t.Fatalf("list = %+v", listed)
	}

	req, _ = http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/push/subscriptions/"+created.ID, nil)
	req.Header.Set("Authorization", "Bearer root")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete = %d, want 204", resp.StatusCode)
	}
	req, _ = http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/push/subscriptions/"+created.ID, nil)
	req.Header.Set("Authorization", "Bearer root")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("second delete = %d, want 404", resp.StatusCode)
	}
}

func TestPushSubscribeRejectsInvalidEndpoints(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	key := newUATestKey(t)

	for _, endpoint := range []string{
		"https://127.0.0.1/x",
		"http://fcm.googleapis.com/x",
		"https://evil.example/x",
	} {
		body := fmt.Sprintf(`{"endpoint":%q,"keys":{"p256dh":%q,"auth":%q}}`, endpoint, key.p256dh, key.auth)
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/push/subscriptions", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer root")
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("endpoint %q = %d, want 400", endpoint, resp.StatusCode)
		}
	}
}

func TestPushSubscriptionLimitOverHTTP(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	key := newUATestKey(t)
	for i := 0; i < session.MaxPushSubscriptions; i++ {
		addPushSubscription(t, s, fmt.Sprintf("https://fcm.googleapis.com/fcm/send/%d", i), "https://example.test", key)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	body := fmt.Sprintf(`{"endpoint":"https://fcm.googleapis.com/fcm/send/overflow","keys":{"p256dh":%q,"auth":%q}}`, key.p256dh, key.auth)
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/push/subscriptions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer root")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("over-limit subscribe = %d, want 409", resp.StatusCode)
	}
}

func TestPendingApprovalSendsOnePush(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	key := newUATestKey(t)
	ts, captured := newFakePushServer(t, http.StatusCreated)
	configurePushTestServer(s, ts.Client())
	addPushSubscription(t, s, ts.URL+"/push", "https://app.example", key)

	backend := approvalBackend{st: s.st, runID: "run-1", session: "ses-1", onPending: s.notifyPendingApproval}
	id, err := backend.RequestWithReason(context.Background(), "bash", `{"command":"echo secret-args"}`, "")
	if err != nil {
		t.Fatal(err)
	}

	select {
	case push := <-captured:
		plaintext := decryptPushPayload(t, push.body, key)
		var payload struct {
			WebPush      int `json:"web_push"`
			Notification struct {
				Title    string `json:"title"`
				Body     string `json:"body"`
				Navigate string `json:"navigate"`
				Tag      string `json:"tag"`
			} `json:"notification"`
		}
		if err := json.Unmarshal(plaintext, &payload); err != nil {
			t.Fatalf("payload JSON: %v (%q)", err, plaintext)
		}
		if payload.WebPush != 8030 {
			t.Fatalf("web_push = %d", payload.WebPush)
		}
		if !strings.HasPrefix(payload.Notification.Navigate, "https://app.example") ||
			!strings.Contains(payload.Notification.Navigate, "approval="+id) {
			t.Fatalf("navigate = %q", payload.Notification.Navigate)
		}
		if payload.Notification.Tag != "approval-"+id {
			t.Fatalf("tag = %q", payload.Notification.Tag)
		}
		if payload.Notification.Title != "Approval needed" || payload.Notification.Body != "bash is waiting for your decision" {
			t.Fatalf("notification = %+v", payload.Notification)
		}
		for _, secret := range []string{"secret-args", "echo", `"command"`} {
			if strings.Contains(string(plaintext), secret) {
				t.Fatalf("payload leaked approval args %q: %s", secret, plaintext)
			}
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no push was sent for the pending approval")
	}
	select {
	case extra := <-captured:
		t.Fatalf("unexpected second push: %+v", extra)
	case <-time.After(100 * time.Millisecond):
	}

	// Success records the delivery.
	deadline := time.Now().Add(2 * time.Second)
	for {
		subs, err := s.st.ListPushSubscriptions(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(subs) == 1 && subs[0].LastSuccessAt != 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("subscription result = %+v, want a recorded success", subs)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestPushGoneRemovesSubscription(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	key := newUATestKey(t)
	ts, _ := newFakePushServer(t, http.StatusGone)
	configurePushTestServer(s, ts.Client())
	addPushSubscription(t, s, ts.URL+"/push", "https://app.example", key)

	handler := httptest.NewServer(s.handler())
	defer handler.Close()
	req, _ := http.NewRequest(http.MethodPost, handler.URL+"/api/v1/push/test", nil)
	req.Header.Set("Authorization", "Bearer root")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Sent int `json:"sent"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&result)
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted || result.Sent != 0 {
		t.Fatalf("push test = %d %+v, want 202 sent=0", resp.StatusCode, result)
	}
	subs, err := s.st.ListPushSubscriptions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(subs) != 0 {
		t.Fatalf("gone subscription was not deleted: %+v", subs)
	}
}

func TestPushCookiePostRequiresCSRF(t *testing.T) {
	s, ts := newWebTestServer(t)
	id, _, err := s.sessions.Mint(operatorAuthInfo(), "token", listenerLoopback, "")
	if err != nil {
		t.Fatal(err)
	}
	resp := doRequest(t, http.MethodPost, ts.URL+"/api/v1/push/subscriptions", "{}",
		map[string]string{"Content-Type": "application/json"},
		&http.Cookie{Name: webSessionCookiePlain, Value: id})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cookie POST without CSRF = %d, want 403", resp.StatusCode)
	}
}
