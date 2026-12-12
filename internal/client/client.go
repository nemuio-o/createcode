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

const DefaultBaseURL = "http://127.0.0.1:8090"

type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

func New(baseURL, token string) *Client {
	return &Client{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		token:   strings.TrimSpace(token),
		http:    &http.Client{},
	}
}

func FromEnv() *Client {
	return FromEnvURL(os.Getenv("CREATECODE_SERVER_URL"))
}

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

func (c *Client) BaseURL() string { return c.baseURL }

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
