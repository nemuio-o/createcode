package provider

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// ErrTimeout reports that the provider could not be reached or did not start to
// answer in time. It is
// deliberately not a context.DeadlineExceeded: callers read that one as "the user
// stopped the run".
var ErrTimeout = errors.New("the model provider did not answer in time")

type transientError struct{ err error }

func (e *transientError) Error() string { return e.err.Error() }
func (e *transientError) Unwrap() error { return e.err }

// Transient marks err as a failure that the same request may not hit again.
func Transient(err error) error { return &transientError{err} }

// IsTransient reports whether sending the same request again can succeed.
func IsTransient(err error) bool {
	var t *transientError
	return errors.As(err, &t)
}

func transientStatus(code int) bool {
	return code == http.StatusRequestTimeout || code == http.StatusConflict ||
		code == http.StatusTooManyRequests || code >= 500
}

const defaultAnswerStart = 180 * time.Second

// answerStartTimeout is how long a streamed answer may take to start. Set
// CREATECODE_ANSWER_START_TIMEOUT to a duration such as 5m, or to 0 for no limit.
func answerStartTimeout() time.Duration {
	raw := strings.TrimSpace(os.Getenv("CREATECODE_ANSWER_START_TIMEOUT"))
	if raw == "" {
		return defaultAnswerStart
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d < 0 {
		log.Printf("CREATECODE_ANSWER_START_TIMEOUT=%q is not a valid duration; using %s", raw, defaultAnswerStart)
		return defaultAnswerStart
	}
	return d
}

// modelTransport limits how long a streamed answer may take to start, never how
// long it takes to finish. A request without streaming has no visible start, so it
// has no limit. A connection that is gone is noticed either way: connecting and the
// TLS handshake keep their limits, and an open connection is probed (TCP
// keep-alive, HTTP/2 ping).
type modelTransport struct{ stream, whole http.RoundTripper }

func (t modelTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get("Accept") == "text/event-stream" {
		return t.stream.RoundTrip(req)
	}
	return t.whole.RoundTrip(req)
}

func newModelTransport(start time.Duration) modelTransport {
	build := func(start time.Duration) *http.Transport {
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.ResponseHeaderTimeout = start
		t.HTTP2 = &http.HTTP2Config{SendPingTimeout: 30 * time.Second, PingTimeout: 30 * time.Second}
		return t
	}
	return modelTransport{stream: build(start), whole: build(0)}
}

// Shared by all clients, so that connections are reused between runs.
var sharedTransport = sync.OnceValue(func() modelTransport { return newModelTransport(answerStartTimeout()) })

func newHTTPClient() *http.Client { return &http.Client{Transport: sharedTransport()} }

// requestError describes a request that got no usable answer. what names the step
// ("request failed", "read response").
func requestError(ctx context.Context, what string, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("%s: %w", what, withoutQuery(err))
	}
	var timeout net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &timeout) && timeout.Timeout()) {
		return Transient(fmt.Errorf("%w: %s: %v", ErrTimeout, what, withoutQuery(err)))
	}
	wrapped := fmt.Errorf("%s: %w", what, withoutQuery(err))
	if permanentNetworkError(err) {
		return wrapped
	}
	return Transient(wrapped)
}

// permanentNetworkError covers what waiting does not fix: a certificate that is
// not trusted, and a local model server that is not running.
func permanentNetworkError(err error) bool {
	var cert *tls.CertificateVerificationError
	var authority x509.UnknownAuthorityError
	var host x509.HostnameError
	if errors.As(err, &cert) || errors.As(err, &authority) || errors.As(err, &host) {
		return true
	}
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		if addr, ok := op.Addr.(*net.TCPAddr); ok && addr.IP.IsLoopback() {
			return true
		}
	}
	return false
}

// withoutQuery keeps keys that a provider takes in the URL out of error texts.
func withoutQuery(err error) error {
	var ue *url.Error
	if !errors.As(err, &ue) {
		return err
	}
	clean, _, found := strings.Cut(ue.URL, "?")
	if !found {
		return err
	}
	return &url.Error{Op: ue.Op, URL: clean, Err: ue.Err}
}
