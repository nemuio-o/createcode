//go:build windows

package main

import (
	"context"
	"net"
	"net/http"

	winio "github.com/Microsoft/go-winio"
)

func newBridgeHTTPClient(pipePath string) (*http.Client, error) {
	transport := &http.Transport{}
	if pipePath != "" {
		transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			if address == "createcode.local:80" {
				return winio.DialPipeContext(ctx, pipePath)
			}
			return (&net.Dialer{}).DialContext(ctx, network, address)
		}
	}
	return &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
}
