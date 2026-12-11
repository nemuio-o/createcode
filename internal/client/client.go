// Package client is the HTTP client for a createcode server. Front ends (the
// CLI, scripts) use it instead of opening the database and calling the model
// provider in-process, which is what keeps the server, desktop app and CLI
// separate components.
package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/localauth"
)

// DefaultBaseURL is where `createcode serve` listens by default.
const DefaultBaseURL = "http://127.0.0.1:8090"

// Client speaks the server's /api/v1 API with a bearer token.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

// New returns a client for baseURL. The token is sent as `Authorization:
// Bearer`; the server rejects requests without one.
func New(baseURL, token string) *Client {
	return &Client{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		token:   strings.TrimSpace(token),
		http:    &http.Client{},
	}
}

// FromEnv builds a client from CREATECODE_SERVER_URL (default DefaultBaseURL)
// and CREATECODE_TOKEN, falling back to CREATECODE_SERVE_TOKEN.
func FromEnv() *Client {
	return FromEnvURL(os.Getenv("CREATECODE_SERVER_URL"))
}

// FromEnvURL is FromEnv with an explicit base URL; CREATECODE_SERVER_URL and
// DefaultBaseURL apply when baseURL is empty. The token still comes from the
// environment, so a `--server` flag never has to carry a secret.
func FromEnvURL(baseURL string) *Client {
	base := strings.TrimSpace(baseURL)
	if base == "" {
		base = strings.TrimSpace(os.Getenv("CREATECODE_SERVER_URL"))
	}
	if base == "" {
		base = DefaultBaseURL
	}
	token := strings.TrimSpace(os.Getenv("CREATECODE_TOKEN"))
	if token == "" {
		token = strings.TrimSpace(os.Getenv("CREATECODE_SERVE_TOKEN"))
	}
	if token == "" && localauth.IsLoopbackURL(base) {
		if stored, err := localauth.Load(); err == nil {
			token = stored
		}
	}
	return New(base, token)
}

// BaseURL is the server address this client talks to.
func (c *Client) BaseURL() string { return c.baseURL }

// Problem is the error shape the server returns: RFC 9457 problem+json, with
// the plain `{"error": "..."}` shape accepted for the older handlers.
type Problem struct {
	Status    int    `json:"status"`
	Title     string `json:"title"`
	Detail    string `json:"detail"`
	ErrorText string `json:"error"`
}

func (p *Problem) Error() string {
	msg := strings.TrimSpace(p.Detail)
	if msg == "" {
		msg = strings.TrimSpace(p.Title)
	}
	if msg == "" {
		msg = strings.TrimSpace(p.ErrorText)
	}
	if msg == "" {
		msg = http.StatusText(p.Status)
	}
	if p.Status > 0 {
		return fmt.Sprintf("%d %s", p.Status, msg)
	}
	return msg
}

func (c *Client) do(ctx context.Context, method, path string, body any) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	// Every mutating POST carries an idempotency key, as the API requires.
	if method == http.MethodPost {
		req.Header.Set("Idempotency-Key", newKey())
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		problem := &Problem{Status: resp.StatusCode}
		_ = json.Unmarshal(raw, problem)
		if problem.Title == "" && problem.Detail == "" && problem.ErrorText == "" {
			problem.Detail = strings.TrimSpace(string(raw))
		}
		return nil, problem
	}
	return raw, nil
}

func newKey() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("cli-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// Health reports whether a server answers at BaseURL. An authenticated
// rejection (401/403) still proves the server is up, so it counts as healthy;
// only a transport failure is a hard error.
func (c *Client) Health(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := c.do(ctx, http.MethodGet, "/health", nil)
	if err == nil {
		return nil
	}
	var problem *Problem
	if errors.As(err, &problem) && problem.Status > 0 && problem.Status < 500 {
		return nil
	}
	return err
}

// Version returns the server's product version and API version.
func (c *Client) Version(ctx context.Context) (version, apiVersion string, err error) {
	raw, err := c.do(ctx, http.MethodGet, "/api/v1/version", nil)
	if err != nil {
		return "", "", err
	}
	var out struct {
		Version    string `json:"version"`
		APIVersion string `json:"apiVersion"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", "", err
	}
	return out.Version, out.APIVersion, nil
}

// CreateSession creates a project session and returns its id. An empty cwd
// creates a plain session the server runs in its own directory.
func (c *Client) CreateSession(ctx context.Context, title, cwd, model string) (string, error) {
	body := map[string]string{}
	if title != "" {
		body["title"] = title
	}
	if cwd != "" {
		body["cwd"] = cwd
	}
	if model != "" {
		body["model"] = model
	}
	raw, err := c.do(ctx, http.MethodPost, "/api/v1/sessions", body)
	if err != nil {
		return "", err
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", fmt.Errorf("server returned no session id")
	}
	return out.ID, nil
}

// Prompt runs one prompt to completion on the server and returns the session id
// it ran in plus the assistant reply.
func (c *Client) Prompt(ctx context.Context, sessionID, cwd, prompt, mode, effort string) (string, string, error) {
	body := map[string]any{"prompt": prompt}
	if sessionID != "" {
		body["sessionID"] = sessionID
	}
	if cwd != "" {
		body["cwd"] = cwd
	}
	if mode != "" {
		body["mode"] = mode
	}
	if effort != "" {
		body["effort"] = effort
	}
	raw, err := c.do(ctx, http.MethodPost, "/api/v1/prompt", body)
	if err != nil {
		return "", "", err
	}
	var out struct {
		SessionID string `json:"sessionID"`
		Reply     string `json:"reply"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", "", err
	}
	return out.SessionID, out.Reply, nil
}
