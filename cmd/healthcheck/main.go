package main

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

// /health describes process/database liveness. Container health uses /ready so
// a listener or PostgreSQL restore-checkpoint failure cannot be reported as
// healthy. The server enables self-signed TLS by default; plain HTTP is tried
// only when the HTTPS connection itself fails.
func endpoint(scheme string) string {
	host := strings.TrimSpace(os.Getenv("FORGEC2_HOST"))
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "localhost"
	}
	port := strings.TrimSpace(os.Getenv("FORGEC2_PORT"))
	if port == "" {
		port = "8000"
	}
	return scheme + "://" + net.JoinHostPort(host, port) + "/ready"
}

func check(client *http.Client, url string) (int, error) {
	resp, err := client.Get(url)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	return resp.StatusCode, nil
}

func run(httpsClient, httpClient *http.Client) int {
	if code, err := check(httpsClient, endpoint("https")); err == nil {
		if code == http.StatusOK {
			return 0
		}
		fmt.Fprintf(os.Stderr, "readiness check got status %d\n", code)
		return 1
	}

	code, err := check(httpClient, endpoint("http"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "readiness check failed: %v\n", err)
		return 1
	}
	if code != http.StatusOK {
		fmt.Fprintf(os.Stderr, "readiness check got status %d\n", code)
		return 1
	}
	return 0
}

func main() {
	httpsClient := &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}, //nolint:gosec // probe our own self-signed certificate
	}
	httpClient := &http.Client{Timeout: 5 * time.Second}
	os.Exit(run(httpsClient, httpClient))
}
