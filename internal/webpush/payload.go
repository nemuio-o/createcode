package webpush

import (
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
)

// Notification describes a Declarative Web Push notification (WebKit, iOS
// 18.4+). Navigate must be an absolute http(s) URL.
type Notification struct {
	Title    string
	Body     string
	Navigate string
	Tag      string
	Badge    int
}

type declarativeNotification struct {
	Title    string `json:"title"`
	Body     string `json:"body"`
	Navigate string `json:"navigate"`
	Lang     string `json:"lang"`
	Dir      string `json:"dir"`
	Silent   bool   `json:"silent"`
	Tag      string `json:"tag"`
	AppBadge string `json:"app_badge,omitempty"`
}

type declarativeEnvelope struct {
	WebPush      int                     `json:"web_push"`
	Notification declarativeNotification `json:"notification"`
}

// DeclarativePayload builds the JSON body for a Declarative Web Push
// notification.
func DeclarativePayload(n Notification) ([]byte, error) {
	u, err := url.Parse(strings.TrimSpace(n.Navigate))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("webpush: navigate must be an absolute http(s) URL")
	}
	payload := declarativeEnvelope{
		WebPush: 8030,
		Notification: declarativeNotification{
			Title:    truncateRunes(n.Title, 120),
			Body:     truncateRunes(n.Body, 240),
			Navigate: u.String(),
			Lang:     "en",
			Dir:      "ltr",
			Silent:   false,
			Tag:      n.Tag,
		},
	}
	if n.Badge > 0 {
		payload.Notification.AppBadge = strconv.Itoa(n.Badge)
	}
	return json.Marshal(payload)
}

// truncateRunes caps value at limit runes, ending with an ellipsis when it was
// shortened.
func truncateRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	if limit <= 1 {
		return "…"
	}
	return string(runes[:limit-1]) + "…"
}
