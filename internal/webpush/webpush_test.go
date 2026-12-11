package webpush

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// RFC 8291 section 5 test vector.
const (
	rfcPlaintext = "When I grow up, I want to be a watermelon"
	rfcASPrivate = "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"
	rfcASPublic  = "BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8"
	rfcUAPrivate = "q1dXpw3UpT5VOmu_cf_v6ih07Aems3njxI-JWgLcM94"
	rfcUAPublic  = "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"
	rfcAuth      = "BTBZMqHH6r4Tts7J_aSIgg"
	rfcSalt      = "DGv6ra1nlYgDCS1FRnbzlw"
)

func b64(t *testing.T, value string) []byte {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// decryptBody implements the RFC 8291 receiving side for tests.
func decryptBody(t *testing.T, body []byte, uaPrivateB64, authB64 string) []byte {
	t.Helper()
	if len(body) < 21 {
		t.Fatal("body is too short")
	}
	salt := body[:16]
	if rs := binary.BigEndian.Uint32(body[16:20]); rs != recordSize {
		t.Fatalf("record size = %d, want %d", rs, recordSize)
	}
	idLen := int(body[20])
	if len(body) < 21+idLen {
		t.Fatal("body keyid is truncated")
	}
	keyID := body[21 : 21+idLen]
	ciphertext := body[21+idLen:]

	curve := ecdh.P256()
	uaPrivate, err := curve.NewPrivateKey(b64(t, uaPrivateB64))
	if err != nil {
		t.Fatal(err)
	}
	asPublic, err := curve.NewPublicKey(keyID)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := uaPrivate.ECDH(asPublic)
	if err != nil {
		t.Fatal(err)
	}
	auth := b64(t, authB64)

	info := append([]byte("WebPush: info\x00"), uaPrivate.PublicKey().Bytes()...)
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
		t.Fatalf("GCM open: %v", err)
	}
	if len(record) == 0 || record[len(record)-1] != 0x02 {
		t.Fatal("missing padding delimiter")
	}
	return record[:len(record)-1]
}

func TestEncryptRFC8291Vector(t *testing.T) {
	if got := base64.RawURLEncoding.EncodeToString(b64(t, rfcUAPrivate)); got != rfcUAPrivate {
		t.Fatalf("vector setup mismatch: %s", got)
	}
	reader := io.MultiReader(bytes.NewReader(b64(t, rfcASPrivate)), bytes.NewReader(b64(t, rfcSalt)))
	body, err := Encrypt([]byte(rfcPlaintext), rfcUAPublic, rfcAuth, reader)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(body[:16], b64(t, rfcSalt)) {
		t.Fatal("salt did not come from the deterministic reader")
	}
	if got := base64.RawURLEncoding.EncodeToString(body[21 : 21+int(body[20])]); got != rfcASPublic {
		t.Fatalf("ephemeral public key = %q, want vector key", got)
	}
	if got := string(decryptBody(t, body, rfcUAPrivate, rfcAuth)); got != rfcPlaintext {
		t.Fatalf("decrypted = %q, want %q", got, rfcPlaintext)
	}
}

func TestEncryptRoundTripWithGeneratedSubscription(t *testing.T) {
	curve := ecdh.P256()
	uaPrivate, err := curve.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	auth := bytes.Repeat([]byte{7}, 16)
	p256dh := base64.RawURLEncoding.EncodeToString(uaPrivate.PublicKey().Bytes())
	authB64 := base64.RawURLEncoding.EncodeToString(auth)

	body, err := Encrypt([]byte("hello"), p256dh, authB64, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(decryptBody(t, body, base64.RawURLEncoding.EncodeToString(uaPrivate.Bytes()), authB64)); got != "hello" {
		t.Fatalf("decrypted = %q, want hello", got)
	}
}

func TestEncryptRejectsOversizedPayload(t *testing.T) {
	if _, err := Encrypt(make([]byte, maxPlaintext+1), rfcUAPublic, rfcAuth, nil); err == nil {
		t.Fatal("oversized payload was accepted")
	}
}

func TestDeclarativePayload(t *testing.T) {
	longTitle := strings.Repeat("t", 130)
	longBody := strings.Repeat("b", 250)
	payload, err := DeclarativePayload(Notification{
		Title:    longTitle,
		Body:     longBody,
		Navigate: "https://example.test/?approval=1",
		Tag:      "approval-1",
		Badge:    3,
	})
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		WebPush      int `json:"web_push"`
		Notification struct {
			Title    string `json:"title"`
			Body     string `json:"body"`
			Navigate string `json:"navigate"`
			Lang     string `json:"lang"`
			Dir      string `json:"dir"`
			Tag      string `json:"tag"`
			AppBadge string `json:"app_badge"`
		} `json:"notification"`
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.WebPush != 8030 {
		t.Fatalf("web_push = %d, want 8030", decoded.WebPush)
	}
	if len([]rune(decoded.Notification.Title)) != 120 || !strings.HasSuffix(decoded.Notification.Title, "…") {
		t.Fatalf("title = %q", decoded.Notification.Title)
	}
	if len([]rune(decoded.Notification.Body)) != 240 || !strings.HasSuffix(decoded.Notification.Body, "…") {
		t.Fatalf("body length = %d", len([]rune(decoded.Notification.Body)))
	}
	if decoded.Notification.Lang != "en" || decoded.Notification.Dir != "ltr" {
		t.Fatalf("lang/dir = %q/%q", decoded.Notification.Lang, decoded.Notification.Dir)
	}
	if decoded.Notification.AppBadge != "3" {
		t.Fatalf("app_badge = %q, want 3", decoded.Notification.AppBadge)
	}

	noBadge, err := DeclarativePayload(Notification{Title: "t", Body: "b", Navigate: "http://example.test/"})
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(noBadge, &raw); err != nil {
		t.Fatal(err)
	}
	notification := raw["notification"].(map[string]any)
	if _, ok := notification["app_badge"]; ok {
		t.Fatal("app_badge should be omitted when the badge is zero")
	}
}

func TestDeclarativePayloadRejectsInvalidNavigate(t *testing.T) {
	for _, navigate := range []string{"", "/relative", "javascript:alert(1)", "ftp://example.test/"} {
		if _, err := DeclarativePayload(Notification{Title: "t", Navigate: navigate}); err == nil {
			t.Fatalf("navigate %q was accepted", navigate)
		}
	}
}

func TestValidateEndpoint(t *testing.T) {
	valid := []string{
		"https://fcm.googleapis.com/fcm/send/abc",
		"https://android.googleapis.com/gcm/send/abc",
		"https://updates.push.services.mozilla.com/wpush/v2/abc",
		"https://web.push.apple.com/QGvabc",
		"https://abc.push.apple.com/x",
		"https://wns2-par02p.notify.windows.com/w/?token=abc",
		"https://foo.push.microsoft.com/x",
		"https://fcm.googleapis.com:443/x",
	}
	for _, endpoint := range valid {
		if err := ValidateEndpoint(endpoint); err != nil {
			t.Errorf("ValidateEndpoint(%q) = %v", endpoint, err)
		}
	}
	invalid := []string{
		"",
		"http://fcm.googleapis.com/x",
		"https://127.0.0.1/x",
		"https://[::1]/x",
		"https://evil.example/x",
		"https://user:pass@fcm.googleapis.com/x",
		"https://fcm.googleapis.com:8443/x",
		"https://notfcm.googleapis.com/x",
		"https://" + strings.Repeat("a", maxEndpointLength) + ".example/x",
	}
	for _, endpoint := range invalid {
		if err := ValidateEndpoint(endpoint); err == nil {
			t.Errorf("ValidateEndpoint(%q) accepted an invalid endpoint", endpoint)
		}
	}
}

func TestSenderDeliversAndVerifiesVAPID(t *testing.T) {
	curve := ecdh.P256()
	uaPrivate, err := curve.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	authB64 := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{9}, 16))
	p256dh := base64.RawURLEncoding.EncodeToString(uaPrivate.PublicKey().Bytes())

	keys, err := GenerateVAPID()
	if err != nil {
		t.Fatal(err)
	}

	type captured struct {
		headers http.Header
		body    []byte
	}
	got := make(chan captured, 1)
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got <- captured{headers: r.Header.Clone(), body: body}
		w.WriteHeader(http.StatusCreated)
	}))
	defer ts.Close()

	sender := &Sender{
		Keys:      keys,
		Client:    ts.Client(),
		Now:       func() time.Time { return time.Unix(1700000000, 0) },
		AllowHost: func(string) bool { return true },
	}
	payload := []byte(`{"web_push":8030}`)
	status, err := sender.Send(context.Background(), Subscription{Endpoint: ts.URL + "/push", P256DH: p256dh, Auth: authB64}, payload, Options{TTL: 120, Urgency: "high", Topic: "approval-1"})
	if err != nil || status != http.StatusCreated {
		t.Fatalf("Send = %d, %v", status, err)
	}
	result := <-got
	if result.headers.Get("Content-Encoding") != "aes128gcm" ||
		result.headers.Get("Content-Type") != "application/octet-stream" ||
		result.headers.Get("TTL") != "120" ||
		result.headers.Get("Urgency") != "high" ||
		result.headers.Get("Topic") != "approval-1" {
		t.Fatalf("headers = %+v", result.headers)
	}
	if decrypted := decryptBody(t, result.body, base64.RawURLEncoding.EncodeToString(uaPrivate.Bytes()), authB64); !bytes.Equal(decrypted, payload) {
		t.Fatalf("decrypted payload = %q", decrypted)
	}
	verifyVAPID(t, result.headers.Get("Authorization"), keys.PublicKey(), "https://"+strings.TrimPrefix(ts.URL, "https://"))
}

func verifyVAPID(t *testing.T, header, publicKey, audience string) {
	t.Helper()
	header = strings.TrimPrefix(header, "vapid ")
	parts := strings.Split(header, ", ")
	if len(parts) != 2 {
		t.Fatalf("authorization = %q", header)
	}
	token := strings.TrimPrefix(parts[0], "t=")
	if got := strings.TrimPrefix(parts[1], "k="); got != publicKey {
		t.Fatalf("k = %q, want %q", got, publicKey)
	}
	segments := strings.Split(token, ".")
	if len(segments) != 3 {
		t.Fatalf("jwt segments = %d", len(segments))
	}
	claimsJSON, err := base64.RawURLEncoding.DecodeString(segments[1])
	if err != nil {
		t.Fatal(err)
	}
	var claims struct {
		Aud string `json:"aud"`
		Exp int64  `json:"exp"`
		Sub string `json:"sub"`
	}
	if err := json.Unmarshal(claimsJSON, &claims); err != nil {
		t.Fatal(err)
	}
	if claims.Aud != audience {
		t.Fatalf("aud = %q, want %q", claims.Aud, audience)
	}
	if claims.Sub == "" {
		t.Fatal("sub is empty")
	}
	signature, err := base64.RawURLEncoding.DecodeString(segments[2])
	if err != nil || len(signature) != 64 {
		t.Fatalf("signature = %d bytes, err %v", len(signature), err)
	}
	publicRaw, err := base64.RawURLEncoding.DecodeString(publicKey)
	if err != nil {
		t.Fatal(err)
	}
	x, y := elliptic.Unmarshal(elliptic.P256(), publicRaw)
	if x == nil {
		t.Fatal("invalid public key")
	}
	digest := sha256.Sum256([]byte(segments[0] + "." + segments[1]))
	r := new(big.Int).SetBytes(signature[:32])
	s := new(big.Int).SetBytes(signature[32:])
	if !ecdsa.Verify(&ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}, digest[:], r, s) {
		t.Fatal("VAPID signature did not verify")
	}
}

func TestSenderReturnsErrGone(t *testing.T) {
	curve := ecdh.P256()
	uaPrivate, err := curve.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := GenerateVAPID()
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusGone)
	}))
	defer ts.Close()
	sender := &Sender{Keys: keys, Client: ts.Client(), AllowHost: func(string) bool { return true }}
	status, err := sender.Send(context.Background(), Subscription{
		Endpoint: ts.URL + "/push",
		P256DH:   base64.RawURLEncoding.EncodeToString(uaPrivate.PublicKey().Bytes()),
		Auth:     base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{1}, 16)),
	}, []byte("x"), Options{})
	if status != http.StatusGone || !errors.Is(err, ErrGone) {
		t.Fatalf("Send = %d, %v; want 410 ErrGone", status, err)
	}
}

func TestSenderRejectsDisallowedHost(t *testing.T) {
	keys, err := GenerateVAPID()
	if err != nil {
		t.Fatal(err)
	}
	sender := &Sender{Keys: keys}
	_, err = sender.Send(context.Background(), Subscription{Endpoint: "https://evil.example/x", P256DH: rfcUAPublic, Auth: rfcAuth}, []byte("x"), Options{})
	if err == nil {
		t.Fatal("disallowed host was accepted")
	}
}

func TestParseVAPIDPrivateRoundTrip(t *testing.T) {
	keys, err := GenerateVAPID()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseVAPIDPrivate(keys.PrivateString())
	if err != nil {
		t.Fatal(err)
	}
	if parsed.PublicKey() != keys.PublicKey() {
		t.Fatal("parsed public key differs")
	}
	if _, err := ParseVAPIDPrivate("not-a-key"); err == nil {
		t.Fatal("invalid key was accepted")
	}
}
