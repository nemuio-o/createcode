//go:build !windows

package main

import (
	"errors"
	"net/http"
)

func newBridgeHTTPClient(pipePath string) (*http.Client, error) {
	if pipePath != "" {
		return nil, errors.New("the local Windows connection is available only in the Windows desktop app")
	}
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
}
