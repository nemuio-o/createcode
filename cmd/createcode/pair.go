package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"github.com/nemuio-o/createcode/internal/localauth"
)

const pairHelp = "usage: createcode pair [--addr HOST:PORT]"

// pairCmd asks a running local server for a one-time pairing link and prints it
// with a terminal QR. The token comes from the environment or the stored local
// token; it is never printed.
func pairCmd(args []string) error {
	addr := "127.0.0.1:8090"
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--addr":
			if i+1 >= len(args) {
				return errors.New("--addr requires a value")
			}
			i++
			addr = args[i]
		case strings.HasPrefix(args[i], "--addr="):
			addr = strings.TrimPrefix(args[i], "--addr=")
		case args[i] == "-h" || args[i] == "--help":
			fmt.Fprintln(os.Stdout, pairHelp)
			return nil
		default:
			return fmt.Errorf("unknown pair option %q\n%s", args[i], pairHelp)
		}
	}
	base, err := pairBaseURL(addr)
	if err != nil {
		return err
	}
	token := pairToken()
	if token == "" {
		return errors.New("no local server token found: set CREATECODE_SERVE_TOKEN, or start `createcode serve` once to create ~/.createcode/serve-token")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pairingURL, expires, err := requestPairing(ctx, base, token)
	if err != nil {
		return err
	}

	fmt.Fprintf(os.Stdout, "Pairing URL: %s\n", pairingURL)
	fmt.Fprintf(os.Stdout, "Expires: %s (5 minutes)\n", expires.UTC().Format(time.RFC3339))
	if code, qrErr := qrcode.New(pairingURL, qrcode.Medium); qrErr == nil {
		fmt.Fprint(os.Stdout, code.ToSmallString(false))
	}
	return nil
}

// pairToken reads the bearer token without creating one: pairing against a
// server that is not running must not mint a new local secret.
func pairToken() string {
	if token := strings.TrimSpace(os.Getenv("CREATECODE_SERVE_TOKEN")); token != "" {
		return token
	}
	if token := strings.TrimSpace(os.Getenv("CREATECODE_TOKEN")); token != "" {
		return token
	}
	if stored, err := localauth.Load(); err == nil {
		return strings.TrimSpace(stored)
	}
	return ""
}

// pairBaseURL normalises --addr into an HTTP origin. A scheme is accepted for
// operators who front the server through a proxy.
func pairBaseURL(addr string) (string, error) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return "", errors.New("--addr must not be empty")
	}
	raw := addr
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("invalid --addr %q", addr)
	}
	return strings.TrimRight(raw, "/"), nil
}

// requestPairing posts to /api/v1/web/pairings and returns the URL and expiry.
func requestPairing(ctx context.Context, base, token string) (string, time.Time, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/v1/web/pairings", nil)
	if err != nil {
		return "", time.Time{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Idempotency-Key", fmt.Sprintf("pair-%d", time.Now().UnixNano()))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("server %s is not reachable: %w (start it with `createcode serve --web`)", base, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusCreated {
		return "", time.Time{}, fmt.Errorf("pairing failed: %s", problemMessage(resp.StatusCode, body))
	}
	var out struct {
		URL       string `json:"url"`
		ExpiresAt int64  `json:"expiresAt"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.URL == "" {
		return "", time.Time{}, errors.New("pairing response did not include a URL")
	}
	expires := time.UnixMilli(out.ExpiresAt)
	return out.URL, expires, nil
}

// problemMessage extracts a short error message from a problem+json body.
func problemMessage(status int, body []byte) string {
	var problem struct {
		Detail string `json:"detail"`
		Title  string `json:"title"`
		Error  string `json:"error"`
	}
	if json.Unmarshal(body, &problem) == nil {
		for _, candidate := range []string{problem.Detail, problem.Title, problem.Error} {
			if strings.TrimSpace(candidate) != "" {
				return candidate
			}
		}
	}
	return http.StatusText(status)
}
