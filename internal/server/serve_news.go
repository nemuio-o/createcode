package server

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/session"
)

type newsItem struct {
	Title     string `json:"title"`
	URL       string `json:"url"`
	Published string `json:"published"`
	Source    string `json:"source"`
}
type newsFeed struct {
	Items     []newsItem `json:"items"`
	SourceURL string     `json:"sourceURL"`
	FetchedAt int64      `json:"fetchedAt"`
}

func publicFeedIP(ip net.IP) bool {
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() {
		return false
	}
	if v := ip.To4(); v != nil {
		if v[0] == 0 || v[0] == 100 && v[1] >= 64 && v[1] <= 127 || v[0] == 198 && (v[1] == 18 || v[1] == 19) {
			return false
		}
	}
	return true
}

func validateFeedURL(raw string) error {
	settings := session.DefaultUISettings()
	settings.NewsFeedURL = raw
	if err := settings.Validate(); err != nil {
		return err
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || (u.Port() != "" && u.Port() != "443") {
		return errors.New("use a public HTTPS feed on the standard HTTPS port")
	}
	return nil
}

func feedHTTPClient() *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	transport := &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, errors.New("feed host did not resolve")
		}
		for _, ip := range ips {
			if !publicFeedIP(ip) {
				return nil, errors.New("feed host must resolve only to public addresses")
			}
		}
		// Dial the validated address directly so a later DNS response cannot change the destination.
		return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].String(), port))
	}, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 5 * time.Second}
	return &http.Client{Timeout: 8 * time.Second, Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return errors.New("too many feed redirects")
		}
		return validateFeedURL(req.URL.String())
	}}
}

func parseNewsFeed(reader io.Reader, source string) ([]newsItem, error) {
	var doc struct {
		XMLName xml.Name
		Channel struct {
			Items []struct {
				Title     string `xml:"title"`
				Link      string `xml:"link"`
				Published string `xml:"pubDate"`
			} `xml:"item"`
		} `xml:"channel"`
		Entries []struct {
			Title string `xml:"title"`
			Links []struct {
				Href string `xml:"href,attr"`
				Rel  string `xml:"rel,attr"`
			} `xml:"link"`
			Published string `xml:"published"`
			Updated   string `xml:"updated"`
		} `xml:"entry"`
	}
	if err := xml.NewDecoder(reader).Decode(&doc); err != nil {
		return nil, errors.New("feed could not be parsed as RSS or Atom")
	}
	if doc.XMLName.Local != "rss" && doc.XMLName.Local != "feed" {
		return nil, errors.New("feed must use RSS or Atom")
	}
	base, err := url.Parse(source)
	if err != nil {
		return nil, err
	}
	items := make([]newsItem, 0)
	appendItem := func(title, link, published string) {
		if len(items) >= 20 {
			return
		}
		u, err := url.Parse(strings.TrimSpace(link))
		if err != nil {
			return
		}
		u = base.ResolveReference(u)
		if (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Hostname() == "" {
			return
		}
		host := strings.ToLower(u.Hostname())
		if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
			return
		}
		if ip := net.ParseIP(host); ip != nil && !publicFeedIP(ip) {
			return
		}
		title = strings.TrimSpace(title)
		if title == "" {
			return
		}
		runes := []rune(title)
		if len(runes) > 300 {
			title = string(runes[:300])
		}
		items = append(items, newsItem{Title: title, URL: u.String(), Published: published, Source: base.Hostname()})
	}
	for _, item := range doc.Channel.Items {
		appendItem(item.Title, item.Link, item.Published)
	}
	for _, entry := range doc.Entries {
		for _, link := range entry.Links {
			if link.Rel == "" || link.Rel == "alternate" {
				published := entry.Published
				if published == "" {
					published = entry.Updated
				}
				appendItem(entry.Title, link.Href, published)
				break
			}
		}
	}
	return items, nil
}

func (s *server) handleUINews(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, 405, "method not allowed", "use GET")
		return
	}
	settings, _, err := s.st.ReadUISettings(r.Context())
	if err != nil {
		writeProblem(w, 500, "settings unavailable", err.Error())
		return
	}
	feed := newsFeed{Items: []newsItem{}, SourceURL: settings.NewsFeedURL}
	if settings.NewsFeedURL == "" {
		writeJSON(w, 200, feed)
		return
	}
	if err = validateFeedURL(settings.NewsFeedURL); err != nil {
		writeProblem(w, 400, "invalid news feed", err.Error())
		return
	}
	s.newsMu.Lock()
	defer s.newsMu.Unlock()
	if cached, ok := s.newsCache[settings.NewsFeedURL]; ok && time.Since(time.UnixMilli(cached.FetchedAt)) < 15*time.Minute {
		writeJSON(w, 200, cached)
		return
	}
	client := feedHTTPClient()
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, settings.NewsFeedURL, nil)
	if err != nil {
		writeProblem(w, 400, "invalid news feed", err.Error())
		return
	}
	req.Header.Set("Accept", "application/rss+xml, application/atom+xml, application/xml, text/xml")
	response, err := client.Do(req)
	if err != nil {
		writeProblem(w, 502, "news unavailable", err.Error())
		return
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		writeProblem(w, 502, "news unavailable", "feed server did not return a successful response")
		return
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, (2<<20)+1))
	if err != nil || len(data) > 2<<20 {
		writeProblem(w, 502, "news unavailable", "feed response is too large or incomplete")
		return
	}
	feed.Items, err = parseNewsFeed(strings.NewReader(string(data)), settings.NewsFeedURL)
	if err != nil {
		writeProblem(w, 502, "news unavailable", err.Error())
		return
	}
	feed.FetchedAt = time.Now().UnixMilli()
	s.newsCache = map[string]newsFeed{settings.NewsFeedURL: feed}
	writeJSON(w, 200, feed)
}
