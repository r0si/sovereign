package main

// Pure-logic tests for the optional browser_automation module. They do not
// launch a browser; they pin option parsing, the CDP method whitelist, the
// DevToolsActivePort parser and the loopback-only target URL check.

import (
	"strings"
	"testing"
)

func TestParseBrowserStartOptions(t *testing.T) {
	opts, err := parseBrowserStartOptions("")
	if err != nil || opts.Headless || opts.Proxy != "" {
		t.Fatalf("defaults = %+v, %v", opts, err)
	}
	opts, err = parseBrowserStartOptions("headless=true,proxy=127.0.0.1:8080")
	if err != nil || !opts.Headless || opts.Proxy != "127.0.0.1:8080" {
		t.Fatalf("parsed = %+v, %v", opts, err)
	}
	for _, bad := range []string{
		"headless=maybe",
		"proxy=127.0.0.1",
		"proxy=127.0.0.1:70000",
		"proxy=127.0.0.1:abc",
		"proxy=http://127.0.0.1:8080/path",
		"unknown=1",
		"headless",
	} {
		if _, err := parseBrowserStartOptions(bad); err == nil {
			t.Errorf("parseBrowserStartOptions(%q) must fail", bad)
		}
	}
}

func TestParseBrowserCommand(t *testing.T) {
	req, err := parseBrowserCommand(`{"method":"Page.navigate","params":{"url":"https://example.test/","nested":{"a":1}}}`)
	if err != nil || req.Method != "Page.navigate" || !strings.Contains(string(req.Params), `"url"`) {
		t.Fatalf("valid command: %+v err=%v", req, err)
	}
	// params omitted is valid; null params are dropped.
	if req, err := parseBrowserCommand(`{"method":"Page.enable"}`); err != nil || req.Params != nil {
		t.Fatalf("no params: %+v err=%v", req, err)
	}
	if req, err := parseBrowserCommand(`{"method":"Page.enable","params":null}`); err != nil || req.Params != nil {
		t.Fatalf("null params: %+v err=%v", req, err)
	}
	for _, bad := range []string{
		``,
		`[]`,
		`{"method":"System.exec","params":{"cmd":"whoami"}}`,
		`{"method":"Page.navigate","params":{"url":"x"},"extra":1}`,
		`{"method":"Page.navigate","params":"not-an-object"}`,
		`{"method":"Page.navigate","params":[1,2]}`,
		`{"method":123}`,
		`{"params":{}}`,
		`{"method":"Page.navigate","params":{"blob":"` + strings.Repeat("x", baMaxParamsBytes) + `"}}`,
	} {
		if _, err := parseBrowserCommand(bad); err == nil {
			t.Errorf("parseBrowserCommand(%.60q) must fail", bad)
		}
	}
}

func TestBrowserMethodWhitelistsAgree(t *testing.T) {
	// The agent whitelist (this map) and the server's p2BrowserMethods must
	// stay identical; both are pinned here against one literal list so a
	// one-sided edit fails on whichever side runs its package tests.
	want := []string{
		"Browser.getVersion", "Page.enable", "Page.navigate", "Page.reload",
		"Page.captureScreenshot", "Page.printToPDF", "Page.getNavigationHistory",
		"Runtime.enable", "Runtime.evaluate",
		"Input.dispatchKeyEvent", "Input.dispatchMouseEvent", "Input.insertText",
		"Network.enable", "Network.getCookies", "Network.getAllCookies", "Network.clearBrowserCache",
		"DOM.getDocument", "DOM.querySelector", "DOM.getOuterHTML", "DOM.getBoxModel",
		"Emulation.setDeviceMetricsOverride", "Emulation.clearDeviceMetricsOverride",
		"Target.getTargets", "Target.activateTarget",
	}
	if len(browserAutomationMethods) != len(want) {
		t.Fatalf("whitelist size %d, want %d", len(browserAutomationMethods), len(want))
	}
	for _, m := range want {
		if !browserAutomationMethods[m] {
			t.Errorf("agent whitelist is missing %q", m)
		}
	}
	if browserAutomationMethods["System.exec"] || browserAutomationMethods["Browser.close"] {
		t.Error("dangerous method leaked into the whitelist")
	}
}

func TestParseDevToolsActivePort(t *testing.T) {
	port, err := parseDevToolsActivePort("54321\n/devtools/browser/abc-123\r\n")
	if err != nil || port != 54321 {
		t.Fatalf("port=%d err=%v", port, err)
	}
	for _, bad := range []string{"", "\n", "0\n/x", "70000\n/x", "abc\n/x"} {
		if _, err := parseDevToolsActivePort(bad); err == nil {
			t.Errorf("parseDevToolsActivePort(%q) must fail", bad)
		}
	}
}

func TestBrowserTargetURLOnlyLoopback(t *testing.T) {
	ok := []string{
		"ws://127.0.0.1:9222/devtools/page/ABC",
		"ws://localhost:9223/devtools/page/ABC",
		"ws://[::1]:9224/devtools/page/ABC",
	}
	for _, u := range ok {
		if _, err := browserTargetURL(u); err != nil {
			t.Errorf("browserTargetURL(%q) = %v, want ok", u, err)
		}
	}
	for _, u := range []string{
		"",
		"wss://127.0.0.1:9222/devtools/page/ABC",
		"ws://10.0.0.5:9222/devtools/page/ABC",
		"ws://127.0.0.1.evil.test:9222/devtools/page/ABC",
		"ws://127.0.0.1:9222.evil.test/devtools/page/ABC",
		"http://127.0.0.1:9222/devtools/page/ABC",
		"ws://localhost:9222",
	} {
		if _, err := browserTargetURL(u); err == nil {
			t.Errorf("browserTargetURL(%q) must fail", u)
		}
	}
}

func TestBuildBrowserArgs(t *testing.T) {
	args := buildBrowserArgs(`C:\Temp\fc2-browser-1`, browserOptions{Headless: true, Proxy: "127.0.0.1:8080"}, "")
	joined := strings.Join(args, " ")
	for _, want := range []string{"--remote-debugging-port=0", `--user-data-dir=C:\Temp\fc2-browser-1`, "--headless=new", "--proxy-server=127.0.0.1:8080", "about:blank"} {
		if !strings.Contains(joined, want) {
			t.Errorf("args missing %q: %s", want, joined)
		}
	}
	if strings.Contains(strings.Join(buildBrowserArgs("/tmp/p", browserOptions{}, ""), " "), "--headless") {
		t.Error("headful start must not pass --headless")
	}
}

func TestBrowserSessionIDOK(t *testing.T) {
	if !browserSessionIDOK("br-0123456789abcdef") || !browserSessionIDOK("br-A_b-9") {
		t.Error("valid ids must pass")
	}
	for _, bad := range []string{"br-", "chat-0123456789abcdef", "br-has space", "br-pipe|id", "br-" + strings.Repeat("a", 50), "../br-x"} {
		if browserSessionIDOK(bad) {
			t.Errorf("browserSessionIDOK(%q) must fail", bad)
		}
	}
}
