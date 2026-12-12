package webpush

import (
	"errors"
	"net"
	"net/url"
	"strings"
)

const maxEndpointLength = 2048

func ValidateEndpoint(raw string) error {
	return validateEndpoint(raw, nil)
}

func validateEndpoint(raw string, allowHost func(string) bool) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return errors.New("webpush: endpoint is required")
	}
	if len(trimmed) > maxEndpointLength {
		return errors.New("webpush: endpoint is too long")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return errors.New("webpush: invalid endpoint")
	}
	if u.Scheme != "https" {
		return errors.New("webpush: endpoint must use https")
	}
	if u.User != nil {
		return errors.New("webpush: endpoint must not contain credentials")
	}
	if u.Host == "" {
		return errors.New("webpush: endpoint has no host")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return errors.New("webpush: endpoint has no host")
	}
	if allowHost != nil {
		if !allowHost(host) {
			return errors.New("webpush: endpoint host is not allowed")
		}
		return nil
	}
	if port := u.Port(); port != "" && port != "443" {
		return errors.New("webpush: endpoint must use the default port")
	}
	if net.ParseIP(host) != nil {
		return errors.New("webpush: endpoint host must not be an IP literal")
	}
	if !allowedPushHost(host) {
		return errors.New("webpush: endpoint host is not a known push service")
	}
	return nil
}

func allowedPushHost(host string) bool {
	switch host {
	case "fcm.googleapis.com", "android.googleapis.com",
		"updates.push.services.mozilla.com", "push.services.mozilla.com",
		"web.push.apple.com":
		return true
	}
	for _, suffix := range []string{"push.apple.com", "notify.windows.com", "push.microsoft.com"} {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return true
		}
	}
	return false
}
