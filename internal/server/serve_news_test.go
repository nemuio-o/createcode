package server

import (
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNewsFeedParsingAndUnsafeLinks(t *testing.T) {
	for _, sample := range []string{
		`<rss><channel><item><title>Release &amp; notes</title><link>/news/one</link><pubDate>today</pubDate></item><item><title>Bad link</title><link>javascript:alert(1)</link></item><item><title>Local</title><link>http://127.0.0.1/private</link></item></channel></rss>`,
		`<feed xmlns="http://www.w3.org/2005/Atom"><entry><title>Release &amp; notes</title><link href="/news/one" rel="alternate"/><updated>today</updated></entry></feed>`,
	} {
		items, err := parseNewsFeed(strings.NewReader(sample), "https://news.example.com/rss")
		if err != nil || len(items) != 1 || items[0].Title != "Release & notes" || items[0].URL != "https://news.example.com/news/one" {
			t.Fatalf("feed: %+v %v", items, err)
		}
	}
	if _, err := parseNewsFeed(strings.NewReader("<html/>"), "https://example.com/rss"); err == nil {
		t.Fatal("accepted HTML as a feed")
	}
}

func TestNewsFeedNetworkBoundary(t *testing.T) {
	for _, address := range []string{"127.0.0.1", "10.0.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "198.18.0.1", "::1", "fd00::1", "0.0.0.0"} {
		if publicFeedIP(net.ParseIP(address)) {
			t.Errorf("accepted nonpublic address %s", address)
		}
	}
	for _, raw := range []string{"http://example.com/rss", "https://localhost/rss", "https://127.0.0.1/rss", "https://example.com:8443/rss", "https://user:secret@example.com/rss"} {
		if validateFeedURL(raw) == nil {
			t.Errorf("accepted unsafe feed URL")
		}
	}
	s := newTestServer(t, 2, time.Second)
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/ui/news", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"items":[]`) {
		t.Fatalf("empty feed %d %s", w.Code, w.Body)
	}
}
