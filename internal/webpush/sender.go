package webpush

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// ErrGone reports that the push service no longer knows the subscription
// (HTTP 404 or 410). Callers should delete the stored subscription.
var ErrGone = errors.New("webpush: subscription is gone")

// Subscription is one stored push subscription.
type Subscription struct {
	Endpoint string
	P256DH   string
	Auth     string
}

// Options controls delivery headers for one send.
type Options struct {
	TTL     int
	Urgency string
	Topic   string
}

// Sender delivers Web Push messages with VAPID authentication.
type Sender struct {
	Keys      *VAPIDKeys
	Subject   string
	Client    *http.Client
	Now       func() time.Time
	AllowHost func(string) bool
}

const singleSendTimeout = 10 * time.Second

// Send encrypts payload, authenticates with VAPID and posts it to the push
// service. The endpoint is re-validated before every send.
func (s *Sender) Send(ctx context.Context, sub Subscription, payload []byte, opts Options) (int, error) {
	if s.Keys == nil {
		return 0, errors.New("webpush: VAPID keys are not configured")
	}
	if err := validateEndpoint(sub.Endpoint, s.AllowHost); err != nil {
		return 0, err
	}
	body, err := Encrypt(payload, sub.P256DH, sub.Auth, rand.Reader)
	if err != nil {
		return 0, err
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	authorization, err := s.Keys.Authorization(sub.Endpoint, s.Subject, now())
	if err != nil {
		return 0, err
	}
	ttl := opts.TTL
	if ttl <= 0 {
		ttl = 3600
	}
	urgency := opts.Urgency
	if urgency == "" {
		urgency = "high"
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", strconv.Itoa(ttl))
	req.Header.Set("Urgency", urgency)
	if topic := normalizeTopic(opts.Topic); topic != "" {
		req.Header.Set("Topic", topic)
	}
	req.Header.Set("Authorization", authorization)

	sendCtx, cancel := context.WithTimeout(ctx, singleSendTimeout)
	defer cancel()

	client := s.client()
	resp, err := client.Do(req.WithContext(sendCtx))
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return resp.StatusCode, ErrGone
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return resp.StatusCode, nil
	default:
		return resp.StatusCode, fmt.Errorf("webpush: push service returned status %d", resp.StatusCode)
	}
}

// client returns a client that never follows redirects.
func (s *Sender) client() *http.Client {
	if s.Client == nil {
		return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}}
	}
	copied := *s.Client
	copied.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &copied
}

// normalizeTopic keeps a valid base64url topic of at most 32 characters and
// otherwise derives a stable replacement from its SHA-256 digest.
func normalizeTopic(topic string) string {
	if topic == "" {
		return ""
	}
	if len(topic) <= 32 && validTopic(topic) {
		return topic
	}
	digest := sha256.Sum256([]byte(topic))
	return base64.RawURLEncoding.EncodeToString(digest[:])[:32]
}

func validTopic(topic string) bool {
	for _, r := range topic {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}
