package provider

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func testClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The server notices a closed connection only once the body is read.
		_, _ = io.Copy(io.Discard, r.Body)
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	return New(srv.URL, "k")
}

func stream(ctx context.Context, c *Client) (*ChatResponse, error) {
	return c.ChatStreamResponse(ctx, "m", []Message{{Role: RoleUser, Content: "hi"}}, nil, ChatOptions{}, nil)
}

func TestStreamedAnswerMustStartInTime(t *testing.T) {
	c := testClient(t, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	c.HTTP = &http.Client{Transport: newModelTransport(50 * time.Millisecond)}
	_, err := stream(context.Background(), c)
	if !errors.Is(err, ErrTimeout) || !IsTransient(err) || errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want a transient ErrTimeout that is not a deadline", err)
	}
}

func TestStartLimitDoesNotCutAnAnswerOff(t *testing.T) {
	const start = 200 * time.Millisecond
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "text/event-stream" {
			time.Sleep(2 * start)
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"whole"}}]}`)
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"a\"}}]}\n\n")
		w.(http.Flusher).Flush()
		time.Sleep(2 * start)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"b\"}}]}\n\ndata: [DONE]\n\n")
	})
	c.HTTP = &http.Client{Transport: newModelTransport(start)}
	resp, err := stream(context.Background(), c)
	if err != nil || resp.Choices[0].Message.Content != "ab" {
		t.Fatalf("stream: resp=%+v err=%v", resp, err)
	}
	resp, err = c.Chat(context.Background(), "m", []Message{{Role: RoleUser, Content: "hi"}}, nil)
	if err != nil || resp.Choices[0].Message.Content != "whole" {
		t.Fatalf("without streaming: resp=%+v err=%v", resp, err)
	}
}

func TestAnswerStartTimeoutSetting(t *testing.T) {
	for raw, want := range map[string]time.Duration{"": 180 * time.Second, "5m": 5 * time.Minute, "0": 0, "soon": 180 * time.Second, "-1s": 180 * time.Second} {
		t.Setenv("CREATECODE_ANSWER_START_TIMEOUT", raw)
		if got := answerStartTimeout(); got != want {
			t.Errorf("%q = %s, want %s", raw, got, want)
		}
	}
	for name, hc := range map[string]*http.Client{
		"openai": New("https://example.test", "k").HTTP, "anthropic": NewAnthropicClient("", "k").HTTP, "gemini": NewGeminiClient("", "k").HTTP,
	} {
		if hc.Timeout != 0 {
			t.Errorf("%s limits the whole answer to %s", name, hc.Timeout)
		}
	}
}

func TestLostConnectionIsTransient(t *testing.T) {
	drop := func(w http.ResponseWriter) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		conn.Close()
	}
	before := testClient(t, func(w http.ResponseWriter, _ *http.Request) { drop(w) })
	during := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"x\"}}]}\n\n")
		w.(http.Flusher).Flush()
		drop(w)
	})
	for name, c := range map[string]*Client{"before the answer": before, "during the answer": during} {
		if _, err := stream(context.Background(), c); !IsTransient(err) {
			t.Errorf("%s: err = %v, want transient", name, err)
		}
	}
}

func TestConnectTimeoutIsNotACancel(t *testing.T) {
	cause := &url.Error{Op: "Post", URL: "https://example.test/v1", Err: context.DeadlineExceeded}
	err := requestError(context.Background(), "request failed", cause)
	if !errors.Is(err, ErrTimeout) || !IsTransient(err) || errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want a transient ErrTimeout that is not a deadline", err)
	}
}

func TestUserStopStaysACancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	c := testClient(t, func(_ http.ResponseWriter, r *http.Request) { cancel(); <-r.Context().Done() })
	_, err := stream(ctx, c)
	if !errors.Is(err, context.Canceled) || IsTransient(err) {
		t.Fatalf("err = %v, want a plain cancel", err)
	}
}

func TestTransientStatuses(t *testing.T) {
	for code, want := range map[int]bool{400: false, 401: false, 402: false, 404: false, 408: true, 409: true, 429: true, 500: true, 503: true} {
		if got := IsTransient(keyError(statusError(code, "x"), 1)); got != want {
			t.Errorf("%d transient = %v, want %v", code, got, want)
		}
	}
}

func TestStoppedLocalServerIsNotTransient(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	c := New(srv.URL, "k")
	srv.Close()
	_, err := stream(context.Background(), c)
	if err == nil || IsTransient(err) {
		t.Fatalf("err = %v, want a permanent failure", err)
	}
}

func TestRequestErrorHidesURLKey(t *testing.T) {
	_, cause := http.Get("http://127.0.0.1:1/v1beta/models/m:generateContent?key=sk-private")
	if cause == nil {
		t.Skip("port 1 answered")
	}
	for _, ctxErr := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		if ctxErr {
			cancel()
		}
		if got := requestError(ctx, "request failed", cause).Error(); strings.Contains(got, "sk-private") || !strings.Contains(got, "generateContent") {
			t.Errorf("error text = %q", got)
		}
		cancel()
	}
}
