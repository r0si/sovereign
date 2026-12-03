//go:build (linux || windows || darwin) && go1.24

package main

import (
	"context"
	"net"
	"net/http"
	"time"
)

// h2cTransportNew builds a net/http transport that speaks HTTP/2 prior
// knowledge ("h2c") over plain TCP for http:// URLs — the wire format the
// server's h2c listener expects — using net/http's first-class unencrypted
// HTTP/2 support, which arrived in Go 1.24. The 30s dialer cap keeps the old
// net.DialTimeout bound so a stalled SYN is not retried forever.
func h2cTransportNew() *http.Transport {
	// Protocols starts nil (defaults); construct it and allow exactly the
	// unencrypted-HTTP/2 protocol — no HTTP/1 fallback.
	tr := &http.Transport{Protocols: new(http.Protocols)}
	tr.Protocols.SetUnencryptedHTTP2(true)
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 30 * time.Second}).DialContext(ctx, network, addr)
	}
	return tr
}
