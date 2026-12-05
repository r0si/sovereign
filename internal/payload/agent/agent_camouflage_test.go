package main

import (
	"net/http"
	"testing"
)

// TestBrowserFetchCamouflageHeaders pins the same-origin fetch shape: a
// Referer page, an Origin on writes, and the Sec-Fetch triple. These are the
// headers a proxy sees on every real browser XHR; without them the beacon is
// recognizable as a custom client even when the User-Agent is perfect.
func TestBrowserFetchCamouflageHeaders(t *testing.T) {
	req, err := http.NewRequest(http.MethodPost, "https://c2.example.test/collect", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	applyBrowserFetchCamouflage(req, "")

	want := map[string]string{
		"Referer":        "https://c2.example.test/",
		"Origin":         "https://c2.example.test",
		"Sec-Fetch-Site": "same-origin",
		"Sec-Fetch-Mode": "cors",
		"Sec-Fetch-Dest": "empty",
	}
	for name, value := range want {
		if got := req.Header.Get(name); got != value {
			t.Fatalf("%s = %q, want %q", name, got, value)
		}
	}
}

// TestBrowserFetchCamouflageRespectsExplicitHeaders proves a profile that
// shapes Referer/Origin/Sec-Fetch wins over the defaults.
func TestBrowserFetchCamouflageRespectsExplicitHeaders(t *testing.T) {
	req, _ := http.NewRequest(http.MethodPost, "https://c2.example.test/collect", nil)
	req.Header.Set("Referer", "https://portal.example.test/dashboard")
	req.Header.Set("Origin", "https://portal.example.test")
	req.Header.Set("Sec-Fetch-Mode", "navigate")
	applyBrowserFetchCamouflage(req, "")

	if got := req.Header.Get("Referer"); got != "https://portal.example.test/dashboard" {
		t.Fatalf("profile Referer overridden: %q", got)
	}
	if got := req.Header.Get("Origin"); got != "https://portal.example.test" {
		t.Fatalf("profile Origin overridden: %q", got)
	}
	if got := req.Header.Get("Sec-Fetch-Mode"); got != "navigate" {
		t.Fatalf("profile Sec-Fetch-Mode overridden: %q", got)
	}
	// Untouched axes still get the default.
	if got := req.Header.Get("Sec-Fetch-Site"); got != "same-origin" {
		t.Fatalf("Sec-Fetch-Site = %q", got)
	}
}

// TestBrowserFetchCamouflageGetAndDomainFront covers a plain GET (browsers do
// not send Origin on fetches) and a domain-fronted URL (the Referer must name
// the front host, not the origin server).
func TestBrowserFetchCamouflageGetAndDomainFront(t *testing.T) {
	req, _ := http.NewRequest(http.MethodGet, "https://origin.example.test/collect", nil)
	applyBrowserFetchCamouflage(req, "cdn.example.test")

	if got := req.Header.Get("Referer"); got != "https://cdn.example.test/" {
		t.Fatalf("Referer = %q, want front host", got)
	}
	if got := req.Header.Get("Origin"); got != "" {
		t.Fatalf("GET Origin = %q, want empty", got)
	}
}
