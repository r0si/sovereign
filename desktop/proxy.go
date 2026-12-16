package main

import (
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type proxyTarget struct {
	url       *url.URL
	transport *http.Transport
	tlsConfig *tls.Config
	jar       http.CookieJar
	reverse   *httputil.ReverseProxy
}

// Proxy transparently forwards /api/*, /health, /ready, and /ws to the active Teamserver.
type Proxy struct {
	mu       sync.RWMutex
	target   *proxyTarget
	wsMu     sync.Mutex
	activeWS map[*websocket.Conn]struct{}
	token    string
}

const (
	proxyTokenHeader     = "X-Sovereign-Desktop-Token"
	proxyTokenQueryParam = "desktop_token"
)

// NewProxy constructs an unconnected desktop reverse proxy.
func NewProxy() *Proxy {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		panic("desktop proxy: cannot generate capability token: " + err.Error())
	}
	return &Proxy{
		activeWS: make(map[*websocket.Conn]struct{}),
		token:    base64.RawURLEncoding.EncodeToString(raw),
	}
}

// Token returns the per-process capability required by the loopback listener.
// It is exposed to the Wails runtime only; the Teamserver never sees it.
func (p *Proxy) Token() string { return p.token }

func (p *Proxy) tokenValid(r *http.Request) bool {
	got := r.Header.Get(proxyTokenHeader)
	if got == "" && (isWebSocketUpgrade(r) || r.URL.Path == "/health") {
		got = r.URL.Query().Get(proxyTokenQueryParam)
	}
	return got != "" && p.token != "" && subtle.ConstantTimeCompare([]byte(got), []byte(p.token)) == 1
}

func stripDesktopToken(r *http.Request) {
	q := r.URL.Query()
	if q.Get(proxyTokenQueryParam) == "" {
		return
	}
	q.Del(proxyTokenQueryParam)
	r.URL.RawQuery = q.Encode()
}

// SetTarget switches the proxy to a new Teamserver URL + TLS configuration and
// closes any previous upstream connections and active WebSockets.
func (p *Proxy) SetTarget(rawURL string, tlsCfg *tls.Config) error {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(rawURL), "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("invalid target server url")
	}
	if tlsCfg == nil {
		tlsCfg = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	transport := &http.Transport{
		TLSClientConfig:       tlsCfg,
		MaxIdleConns:          32,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ForceAttemptHTTP2:     false,
	}

	jar, _ := cookiejar.New(nil)
	rp := &httputil.ReverseProxy{
		Transport:     transport,
		FlushInterval: -1, // Flush immediately for SSE streams.
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(u)
			pr.Out.Host = u.Host
			// Rewrite Origin so upstream CORS / CSRF checks see the Teamserver's own origin.
			if pr.In.Header.Get("Origin") != "" {
				pr.Out.Header.Set("Origin", u.Scheme+"://"+u.Host)
			}
			if pr.In.Header.Get("Referer") != "" {
				pr.Out.Header.Set("Referer", u.Scheme+"://"+u.Host+"/")
			}
			// Fall back to jar cookies if WebView did not attach them.
			if pr.Out.Header.Get("Cookie") == "" {
				if cookies := jar.Cookies(u); len(cookies) > 0 {
					parts := make([]string, 0, len(cookies))
					for _, ck := range cookies {
						parts = append(parts, ck.Name+"="+ck.Value)
					}
					pr.Out.Header.Set("Cookie", strings.Join(parts, "; "))
				}
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			if cookies := resp.Cookies(); len(cookies) > 0 {
				jar.SetCookies(u, cookies)
			}
			rewriteSetCookiesForLoopback(resp.Header)
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, proxyErr error) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"error": fmt.Sprintf("teamserver unreachable: %v", proxyErr),
			})
		},
	}

	p.mu.Lock()
	old := p.target
	p.target = &proxyTarget{
		url:       u,
		transport: transport,
		tlsConfig: tlsCfg,
		jar:       jar,
		reverse:   rp,
	}
	p.mu.Unlock()

	if old != nil {
		old.transport.CloseIdleConnections()
	}
	p.closeAllWebSockets()
	return nil
}

// ClearTarget disconnects the active Teamserver and terminates active WebSockets.
func (p *Proxy) ClearTarget() {
	p.mu.Lock()
	old := p.target
	p.target = nil
	p.mu.Unlock()

	if old != nil {
		old.transport.CloseIdleConnections()
	}
	p.closeAllWebSockets()
}

// ActiveURL returns the currently connected Teamserver URL, or "" if disconnected.
func (p *Proxy) ActiveURL() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.target == nil {
		return ""
	}
	return p.target.url.String()
}

// ServeHTTP handles HTTP, SSE, and WebSocket requests destined for the Teamserver.
func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !p.tokenValid(r) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "unauthorized"})
		return
	}
	// Never forward the desktop capability to the Teamserver.
	stripDesktopToken(r)
	r.Header.Del(proxyTokenHeader)

	p.mu.RLock()
	tgt := p.target
	p.mu.RUnlock()

	if tgt == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"error": "no teamserver connected",
		})
		return
	}

	if isWebSocketUpgrade(r) {
		p.serveWebSocket(w, r, tgt)
		return
	}
	tgt.reverse.ServeHTTP(w, r)
}

func isWebSocketUpgrade(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
}

// rewriteSetCookiesForLoopback strips Domain and Secure attributes (and downgrades
// SameSite=None to Lax) so WebView2 accepts session & CSRF cookies over local loopback.
func rewriteSetCookiesForLoopback(h http.Header) {
	rawCookies := h.Values("Set-Cookie")
	if len(rawCookies) == 0 {
		return
	}
	h.Del("Set-Cookie")
	for _, raw := range rawCookies {
		parts := strings.Split(raw, ";")
		kept := make([]string, 0, len(parts))
		for i, part := range parts {
			trimmed := strings.TrimSpace(part)
			if trimmed == "" {
				continue
			}
			if i == 0 {
				kept = append(kept, trimmed)
				continue
			}
			lower := strings.ToLower(trimmed)
			if lower == "secure" || strings.HasPrefix(lower, "domain=") {
				continue
			}
			if lower == "samesite=none" {
				kept = append(kept, "SameSite=Lax")
				continue
			}
			kept = append(kept, trimmed)
		}
		if len(kept) > 0 {
			h.Add("Set-Cookie", strings.Join(kept, "; "))
		}
	}
}

var wsUpgrader = websocket.Upgrader{
	CheckOrigin: func(*http.Request) bool { return true },
}

func (p *Proxy) registerWS(c *websocket.Conn) {
	p.wsMu.Lock()
	p.activeWS[c] = struct{}{}
	p.wsMu.Unlock()
}

func (p *Proxy) unregisterWS(c *websocket.Conn) {
	p.wsMu.Lock()
	delete(p.activeWS, c)
	p.wsMu.Unlock()
}

func (p *Proxy) closeAllWebSockets() {
	p.wsMu.Lock()
	conns := make([]*websocket.Conn, 0, len(p.activeWS))
	for c := range p.activeWS {
		conns = append(conns, c)
	}
	p.wsMu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
}

func (p *Proxy) serveWebSocket(w http.ResponseWriter, r *http.Request, tgt *proxyTarget) {
	wsScheme := "ws"
	if tgt.url.Scheme == "https" {
		wsScheme = "wss"
	}
	upstreamURL := url.URL{
		Scheme:   wsScheme,
		Host:     tgt.url.Host,
		Path:     r.URL.Path,
		RawQuery: r.URL.RawQuery,
	}

	reqHeaders := http.Header{}
	if cookie := r.Header.Get("Cookie"); cookie != "" {
		reqHeaders.Set("Cookie", cookie)
	} else if tgt.jar != nil {
		if cookies := tgt.jar.Cookies(tgt.url); len(cookies) > 0 {
			parts := make([]string, 0, len(cookies))
			for _, ck := range cookies {
				parts = append(parts, ck.Name+"="+ck.Value)
			}
			reqHeaders.Set("Cookie", strings.Join(parts, "; "))
		}
	}
	reqHeaders.Set("Origin", tgt.url.Scheme+"://"+tgt.url.Host)
	if proto := r.Header.Get("Sec-WebSocket-Protocol"); proto != "" {
		reqHeaders.Set("Sec-WebSocket-Protocol", proto)
	}

	dialer := websocket.Dialer{
		TLSClientConfig:  tgt.tlsConfig,
		HandshakeTimeout: 10 * time.Second,
	}
	upstreamConn, resp, err := dialer.DialContext(r.Context(), upstreamURL.String(), reqHeaders)
	if err != nil {
		status := http.StatusBadGateway
		if resp != nil && resp.StatusCode > 0 {
			status = resp.StatusCode
		}
		http.Error(w, fmt.Sprintf("upstream websocket dial failed: %v", err), status)
		return
	}
	defer upstreamConn.Close()

	respHeader := http.Header{}
	if resp != nil {
		if proto := resp.Header.Get("Sec-WebSocket-Protocol"); proto != "" {
			respHeader.Set("Sec-WebSocket-Protocol", proto)
		}
	}

	clientConn, err := wsUpgrader.Upgrade(w, r, respHeader)
	if err != nil {
		return
	}
	defer clientConn.Close()

	p.registerWS(clientConn)
	p.registerWS(upstreamConn)
	defer p.unregisterWS(clientConn)
	defer p.unregisterWS(upstreamConn)

	done := make(chan struct{}, 2)
	pipe := func(dst, src *websocket.Conn) {
		defer func() { done <- struct{}{} }()
		for {
			msgType, payload, readErr := src.ReadMessage()
			if readErr != nil {
				return
			}
			if writeErr := dst.WriteMessage(msgType, payload); writeErr != nil {
				return
			}
		}
	}

	go pipe(upstreamConn, clientConn)
	go pipe(clientConn, upstreamConn)
	<-done
}
