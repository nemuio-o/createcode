package server

import (
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/session"
	"github.com/nemuio-o/createcode/internal/webpush"
)

// pushVAPIDSecret is the secret-store name holding the VAPID private scalar.
const pushVAPIDSecret = "webpush.vapid"

// publicKeyResponse is the VAPID public key payload.
type pushVAPIDResponse struct {
	PublicKey string `json:"publicKey"`
}

// pushSubscriptionListResponse never contains the endpoint path or its keys.
type pushSubscriptionListResponse struct {
	Items []pushSubscriptionItem `json:"items"`
}

type pushSubscriptionItem struct {
	ID            string `json:"id"`
	Host          string `json:"host"`
	Label         string `json:"label"`
	CreatedAt     int64  `json:"createdAt"`
	LastSuccessAt int64  `json:"lastSuccessAt"`
	Failures      int    `json:"failures"`
}

type pushSubscribeRequest struct {
	Endpoint       string `json:"endpoint"`
	ExpirationTime any    `json:"expirationTime"`
	Keys           struct {
		P256DH string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
	Label string `json:"label"`
}

// vapidKeys returns the lazily loaded VAPID key pair. The private key is stored
// in the secret store and is never logged.
func (s *server) vapidKeys() (*webpush.VAPIDKeys, error) {
	s.pushKeyMu.Lock()
	defer s.pushKeyMu.Unlock()
	if s.pushKeys != nil {
		return s.pushKeys, nil
	}
	load := s.pushKeyLoad
	if load == nil {
		load = loadOrCreateVAPID
	}
	keys, err := load()
	if err != nil {
		return nil, err
	}
	s.pushKeys = keys
	return keys, nil
}

func loadOrCreateVAPID() (*webpush.VAPIDKeys, error) {
	existing, err := config.GetSecret(pushVAPIDSecret)
	if err == nil && strings.TrimSpace(existing) != "" {
		return webpush.ParseVAPIDPrivate(strings.TrimSpace(existing))
	}
	keys, err := webpush.GenerateVAPID()
	if err != nil {
		return nil, err
	}
	if err := config.SetSecret(pushVAPIDSecret, keys.PrivateString()); err != nil {
		return nil, err
	}
	return keys, nil
}

func (s *server) pushSender() (*webpush.Sender, error) {
	keys, err := s.vapidKeys()
	if err != nil {
		return nil, err
	}
	return &webpush.Sender{
		Keys:      keys,
		Subject:   webpush.DefaultSubject,
		Client:    s.pushClient,
		Now:       s.pushNow,
		AllowHost: s.pushAllowHost,
	}, nil
}

// handlePushVAPIDPublicKey returns the application-server public key.
func (s *server) handlePushVAPIDPublicKey(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	keys, err := s.vapidKeys()
	if err != nil {
		writeProblem(w, http.StatusServiceUnavailable, "push unavailable", "web push is unavailable")
		return
	}
	writeJSON(w, http.StatusOK, pushVAPIDResponse{PublicKey: keys.PublicKey()})
}

// handlePushSubscriptions lists or stores push subscriptions.
func (s *server) handlePushSubscriptions(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		s.listPushSubscriptions(w, r)
	case http.MethodPost:
		s.subscribePush(w, r)
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or POST")
	}
}

func (s *server) listPushSubscriptions(w http.ResponseWriter, r *http.Request) {
	subs, err := s.st.ListPushSubscriptions(r.Context())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "list failed", "push subscriptions could not be read")
		return
	}
	items := make([]pushSubscriptionItem, 0, len(subs))
	for _, sub := range subs {
		items = append(items, pushSubscriptionItem{
			ID:            sub.ID,
			Host:          endpointHost(sub.Endpoint),
			Label:         sub.Label,
			CreatedAt:     sub.CreatedAt,
			LastSuccessAt: sub.LastSuccessAt,
			Failures:      sub.Failures,
		})
	}
	writeJSON(w, http.StatusOK, pushSubscriptionListResponse{Items: items})
}

func (s *server) subscribePush(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var body pushSubscribeRequest
	if err := decoder.Decode(&body); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeProblem(w, http.StatusRequestEntityTooLarge, "request too large", "the subscription body exceeds 8 KiB")
			return
		}
		writeProblem(w, http.StatusBadRequest, "invalid body", "the subscription body is invalid")
		return
	}
	// Some browsers pad the base64url key fields; store the unpadded form.
	body.Keys.P256DH = strings.TrimRight(strings.TrimSpace(body.Keys.P256DH), "=")
	body.Keys.Auth = strings.TrimRight(strings.TrimSpace(body.Keys.Auth), "=")
	if err := webpush.ValidateEndpoint(body.Endpoint); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid endpoint", err.Error())
		return
	}
	if err := validatePushKeys(body.Keys.P256DH, body.Keys.Auth); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid keys", err.Error())
		return
	}
	origin, err := normalizeHTTPOrigin(requestOrigin(r))
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid origin", "the request origin could not be determined")
		return
	}
	label := strings.TrimSpace(body.Label)
	if runes := []rune(label); len(runes) > 64 {
		label = string(runes[:64])
	}
	id, existed, err := s.st.UpsertPushSubscription(r.Context(), session.PushSubscription{
		Endpoint: body.Endpoint,
		P256DH:   body.Keys.P256DH,
		Auth:     body.Keys.Auth,
		Origin:   origin,
		Label:    label,
	})
	if errors.Is(err, session.ErrPushSubscriptionLimit) {
		writeProblem(w, http.StatusConflict, "subscription limit reached", "at most 32 devices can receive push notifications")
		return
	}
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid subscription", err.Error())
		return
	}
	status := http.StatusCreated
	if existed {
		status = http.StatusOK
	}
	writeJSON(w, status, map[string]string{"id": id})
}

func validatePushKeys(p256dh, auth string) error {
	raw, err := base64.RawURLEncoding.DecodeString(p256dh)
	if err != nil || len(raw) != 65 {
		return errors.New("p256dh must be a 65-byte uncompressed P-256 point")
	}
	if _, err := ecdh.P256().NewPublicKey(raw); err != nil {
		return errors.New("p256dh is not a valid P-256 point")
	}
	authRaw, err := base64.RawURLEncoding.DecodeString(auth)
	if err != nil || len(authRaw) != 16 {
		return errors.New("auth must be 16 bytes")
	}
	return nil
}

// handlePushSubscriptionItem deletes one subscription.
func (s *server) handlePushSubscriptionItem(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use DELETE")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	id := r.PathValue("id")
	deleted, err := s.st.DeletePushSubscription(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "delete failed", "the push subscription could not be deleted")
		return
	}
	if !deleted {
		writeProblem(w, http.StatusNotFound, "not found", "no push subscription "+id)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handlePushTest sends a test notification to every subscription.
func (s *server) handlePushTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	subs, err := s.st.ListPushSubscriptions(r.Context())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "push unavailable", "push subscriptions could not be read")
		return
	}
	sender, err := s.pushSender()
	if err != nil {
		writeProblem(w, http.StatusServiceUnavailable, "push unavailable", "web push is unavailable")
		return
	}
	sent := s.sendPushAll(subs, func(sub session.PushSubscription) bool {
		navigate := strings.TrimRight(sub.Origin, "/") + "/"
		return s.sendPush(r.Context(), sender, sub, "CreateCode test notification", "Web push is configured on this device.", navigate, "createcode-test", "createcode-test", 60)
	})
	writeJSON(w, http.StatusAccepted, map[string]int{"sent": sent})
}

// sendPush builds and delivers one notification. It records the result on the
// subscription and reports whether the push service accepted it.
func (s *server) sendPush(ctx context.Context, sender *webpush.Sender, sub session.PushSubscription, title, body, navigate, tag, topic string, ttl int) bool {
	payload, err := webpush.DeclarativePayload(webpush.Notification{
		Title:    title,
		Body:     body,
		Navigate: navigate,
		Tag:      tag,
	})
	if err != nil {
		return false
	}
	if s.pushSem != nil {
		s.pushSem <- struct{}{}
		defer func() { <-s.pushSem }()
	}
	status, sendErr := sender.Send(ctx, webpush.Subscription{
		Endpoint: sub.Endpoint,
		P256DH:   sub.P256DH,
		Auth:     sub.Auth,
	}, payload, webpush.Options{TTL: ttl, Urgency: "high", Topic: topic})
	log.Printf("web push: %s status %d", endpointHost(sub.Endpoint), status)
	now := time.Now().UnixMilli()
	switch {
	case errors.Is(sendErr, webpush.ErrGone):
		_, _ = s.st.DeletePushSubscription(context.WithoutCancel(ctx), sub.ID)
		return false
	case sendErr != nil:
		_ = s.st.MarkPushResult(context.WithoutCancel(ctx), sub.ID, false, now)
		return false
	default:
		_ = s.st.MarkPushResult(context.WithoutCancel(ctx), sub.ID, true, now)
		return true
	}
}

// approvalPushNotifierKey carries the pending-approval hook into runPromptCore.
type approvalPushNotifierKey struct{}

func withApprovalPushNotifier(ctx context.Context, fn func(session.Approval)) context.Context {
	return context.WithValue(ctx, approvalPushNotifierKey{}, fn)
}

func approvalPushNotifierFrom(ctx context.Context) func(session.Approval) {
	fn, _ := ctx.Value(approvalPushNotifierKey{}).(func(session.Approval))
	return fn
}

// notifyPendingApproval schedules push delivery for a new pending approval. It
// never blocks the run.
func (s *server) notifyPendingApproval(ap session.Approval) {
	if s.st == nil {
		return
	}
	if ap.Status != "" && ap.Status != session.ApprovalPending {
		return
	}
	go s.deliverApprovalPush(ap)
}

func (s *server) deliverApprovalPush(ap session.Approval) {
	subs, err := s.st.ListPushSubscriptions(context.Background())
	if err != nil || len(subs) == 0 {
		return
	}
	sender, err := s.pushSender()
	if err != nil {
		return
	}
	now := time.Now()
	body := ap.Tool + " is waiting for your decision"
	s.sendPushAll(subs, func(sub session.PushSubscription) bool {
		navigate := approvalNavigate(sub.Origin, ap.Session, ap.ID)
		return s.sendPush(context.Background(), sender, sub, "Approval needed", body, navigate,
			"approval-"+ap.ID, "approval-"+ap.ID, approvalPushTTL(ap.ExpiresAt, now))
	})
}

// sendPushAll delivers to every subscription concurrently (sendPush bounds the
// number of requests in flight), so one slow push service never delays the
// other devices. It returns how many deliveries were accepted.
func (s *server) sendPushAll(subs []session.PushSubscription, send func(session.PushSubscription) bool) int {
	var wg sync.WaitGroup
	var sent atomic.Int64
	for _, sub := range subs {
		wg.Add(1)
		go func(sub session.PushSubscription) {
			defer wg.Done()
			if send(sub) {
				sent.Add(1)
			}
		}(sub)
	}
	wg.Wait()
	return int(sent.Load())
}

func approvalNavigate(origin, sessionID, approvalID string) string {
	query := url.Values{}
	query.Set("session", sessionID)
	query.Set("approval", approvalID)
	return strings.TrimRight(origin, "/") + "/?" + query.Encode()
}

func approvalPushTTL(expiresAt int64, now time.Time) int {
	if expiresAt <= 0 {
		return 86400
	}
	seconds := int((expiresAt - now.UnixMilli()) / 1000)
	if seconds < 60 {
		return 60
	}
	if seconds > 86400 {
		return 86400
	}
	return seconds
}

// endpointHost returns only the host component for display and logs.
func endpointHost(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil {
		return ""
	}
	return u.Hostname()
}
