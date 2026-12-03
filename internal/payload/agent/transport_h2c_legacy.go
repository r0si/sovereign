//go:build (linux || windows || darwin) && !go1.24

package main

import (
	"context"
	"crypto/tls"
	"net"
	"time"

	"golang.org/x/net/http2"
)

// h2cTransportNew speaks prior-knowledge HTTP/2 over plain TCP for http://
// URLs, using x/net/http2 because net/http only gained Transport.Protocols in
// Go 1.24 and the Windows 7 build compiles under go1.20. The SA1019 notices on
// these symbols describe the newer API, not a defect in this path.
func h2cTransportNew() *http2.Transport {
	return &http2.Transport{
		AllowHTTP: true,
		DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
			return (&net.Dialer{Timeout: 30 * time.Second}).DialContext(ctx, network, addr)
		},
	}
}
