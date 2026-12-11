package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	fetchDefaultMaxBytes = 2_000_000
	fetchHardMaxBytes    = 5_000_000
	fetchTimeout         = 20 * time.Second
	fetchMaxRedirects    = 5
)

// WebFetchTool fetches a public URL and returns its readable text. Client and
// AllowPrivate are test knobs: AllowPrivate disables the address check so local
// httptest servers can be exercised.
type WebFetchTool struct {
	WS           *Workspace
	Client       *http.Client
	AllowPrivate bool
}

func (WebFetchTool) Name() string { return "webfetch" }
func (WebFetchTool) Description() string {
	return "Fetch a public http(s) URL and return readable text: {url, max_bytes}. HTML is reduced to plain text with its title; text, JSON, and XML are returned as-is. Private, loopback, link-local, and multicast addresses are refused."
}
func (WebFetchTool) RequiresApproval() bool { return true }
func (WebFetchTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"url":{"type":"string"},"max_bytes":{"type":"integer"}},"required":["url"]}`)
}

func (t WebFetchTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		URL      string `json:"url"`
		MaxBytes int    `json:"max_bytes"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return Result{}, err
		}
	}
	u, err := t.checkURL(ctx, a.URL)
	if err != nil {
		return Result{}, err
	}

	limit := a.MaxBytes
	if limit <= 0 {
		limit = fetchDefaultMaxBytes
	}
	if limit > fetchHardMaxBytes {
		limit = fetchHardMaxBytes
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("User-Agent", "createcode/1.0")
	req.Header.Set("Accept", "text/html,text/plain,application/json,application/xml,text/*")

	resp, err := t.httpClient().Do(req)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return Result{}, fmt.Errorf("fetching %s returned HTTP %d", u.Hostname(), resp.StatusCode)
	}

	rawType := resp.Header.Get("Content-Type")
	mediaType := "text/plain"
	if strings.TrimSpace(rawType) != "" {
		mt, _, err := mime.ParseMediaType(rawType)
		if err != nil {
			return Result{}, fmt.Errorf("unreadable content type %q", rawType)
		}
		mediaType = strings.ToLower(mt)
	}
	if !textishContentType(mediaType) {
		return Result{}, fmt.Errorf("unsupported content type %q", rawType)
	}

	body, truncated, err := readLimited(resp.Body, limit)
	if err != nil {
		return Result{}, err
	}

	final := u
	if resp.Request != nil && resp.Request.URL != nil {
		final = resp.Request.URL
	}
	title := final.Hostname()
	text := string(body)
	if isHTMLContentType(mediaType) {
		htmlTitle, htmlText := htmlToText(text)
		if htmlTitle != "" {
			title = htmlTitle
		}
		text = htmlText
	}
	if truncated {
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		text += fmt.Sprintf("[truncated at %d bytes]", limit)
	}
	return Result{Title: title, Output: text}, nil
}

func (t WebFetchTool) checkURL(ctx context.Context, raw string) (*url.URL, error) {
	return GuardURL(ctx, raw, nil, t.AllowPrivate)
}

func (t WebFetchTool) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > fetchMaxRedirects {
		return fmt.Errorf("stopped after %d redirects", fetchMaxRedirects)
	}
	if req.URL == nil {
		return fmt.Errorf("redirect blocked: missing target url")
	}
	if _, err := t.checkURL(req.Context(), req.URL.String()); err != nil {
		return fmt.Errorf("redirect blocked: %w", err)
	}
	return nil
}

func (t WebFetchTool) httpClient() *http.Client {
	if t.Client == nil {
		return SafeHTTPClient(t.AllowPrivate)
	}
	c := *t.Client
	c.Timeout = fetchTimeout
	c.CheckRedirect = t.checkRedirect
	return &c
}

func textishContentType(mediaType string) bool {
	if strings.HasPrefix(mediaType, "text/") {
		return true
	}
	switch mediaType {
	case "application/json", "application/xml", "application/xhtml+xml":
		return true
	}
	return strings.HasPrefix(mediaType, "application/") && strings.HasSuffix(mediaType, "+json")
}

func isHTMLContentType(mediaType string) bool {
	return mediaType == "text/html" || mediaType == "application/xhtml+xml"
}

func readLimited(r io.Reader, limit int) ([]byte, bool, error) {
	body, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		return nil, false, err
	}
	if len(body) > limit {
		return body[:limit], true, nil
	}
	return body, false, nil
}

var (
	fetchTitleRe  = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	fetchScriptRe = regexp.MustCompile(`(?is)<script\b[^>]*>.*?</script\s*>`)
	fetchStyleRe  = regexp.MustCompile(`(?is)<style\b[^>]*>.*?</style\s*>`)
	fetchBlockRe  = regexp.MustCompile(`(?i)</?(?:p|div|br|li|h[1-6]|tr)\b[^>]*>`)
	fetchTagRe    = regexp.MustCompile(`(?s)<[^>]*>`)
	fetchBlankRe  = regexp.MustCompile(`\n{3,}`)
)

func htmlToText(s string) (string, string) {
	title := ""
	if m := fetchTitleRe.FindStringSubmatch(s); len(m) > 1 {
		title = strings.TrimSpace(html.UnescapeString(fetchTagRe.ReplaceAllString(m[1], "")))
	}
	s = fetchScriptRe.ReplaceAllString(s, "")
	s = fetchStyleRe.ReplaceAllString(s, "")
	s = fetchBlockRe.ReplaceAllString(s, "\n")
	s = fetchTagRe.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = fetchBlankRe.ReplaceAllString(s, "\n\n")
	return title, strings.TrimSpace(s)
}
