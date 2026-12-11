package webpush

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"
)

// DefaultSubject is used when a Sender does not configure a subject.
const DefaultSubject = "mailto:createcode@localhost.invalid"

// Authorization builds the Web Push Authorization header value:
// "vapid t=<JWT>, k=<public key>". The JWT audience is the endpoint origin.
func (k *VAPIDKeys) Authorization(endpoint, subject string, now time.Time) (string, error) {
	if k == nil || k.priv == nil {
		return "", errors.New("webpush: VAPID keys are not configured")
	}
	u, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", errors.New("webpush: invalid push endpoint")
	}
	if subject == "" {
		subject = DefaultSubject
	}
	header := map[string]string{"typ": "JWT", "alg": "ES256"}
	claims := map[string]any{
		"aud": u.Scheme + "://" + u.Host,
		"exp": now.Add(12 * time.Hour).Unix(),
		"sub": subject,
	}
	headerJSON, err := json.Marshal(header)
	if err != nil {
		return "", err
	}
	claimsJSON, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	signingInput := base64.RawURLEncoding.EncodeToString(headerJSON) + "." +
		base64.RawURLEncoding.EncodeToString(claimsJSON)
	digest := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, k.priv, digest[:])
	if err != nil {
		return "", err
	}
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	jwt := signingInput + "." + base64.RawURLEncoding.EncodeToString(signature)
	return "vapid t=" + jwt + ", k=" + k.PublicKey(), nil
}
