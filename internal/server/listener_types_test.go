package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/r0si/zshell/internal/db"
	"github.com/r0si/zshell/internal/server/middleware"
)

// TestListenerTypesMatchTheEnforcedSet is the point of the registry: the table the API
// advertises is the table validation enforces. Two copies of this knowledge is how a
// documented transport ends up unbindable.
func TestListenerTypesMatchTheEnforcedSet(t *testing.T) {
	registry := ListenerTypes()
	if len(registry) == 0 {
		t.Fatal("listener type registry is empty")
	}

	seen := map[string]bool{}
	for _, spec := range registry {
		if seen[spec.Scheme] {
			t.Fatalf("duplicate registry entry for %q", spec.Scheme)
		}
		seen[spec.Scheme] = true
		if spec.Label == "" || spec.Description == "" {
			t.Fatalf("%q has no label or description", spec.Scheme)
		}
		if len(spec.Transports) == 0 {
			t.Fatalf("%q carries no agent transport", spec.Scheme)
		}
		if !validateListenerScheme(spec.Scheme) {
			t.Fatalf("%q is advertised but validateListenerScheme rejects it", spec.Scheme)
		}
		if _, ok := ListenerType(strings.ToUpper(spec.Scheme)); !ok {
			t.Fatalf("lookup is not case-insensitive for %q", spec.Scheme)
		}
		// normalizeListenerProtocol must derive the documented Type for every bindable
		// scheme instead of silently falling back to "tcp" (which shipped a dead
		// "running" listener for wss/grpc/mtls once). The expected mapping is spelled
		// out here rather than "anything but tcp", because "tls" IS a TCP listener.
		wantType := map[string]string{
			"http": "http", "https": "http",
			"dns": "dns", "icmp": "icmp", "ssh": "ssh",
			"h2c": "h2c", "udp": "udp", "quic": "quic",
			"tcp": "tcp", "tls": "tcp", "mqtt": "mqtt",
		}[spec.Scheme]
		if wantType == "" {
			t.Fatalf("%q has no expected listener Type in this test; add it when adding a scheme", spec.Scheme)
		}
		var l db.Listener
		l.Scheme = spec.Scheme
		normalizeListenerProtocol(&l)
		if l.Type != wantType {
			t.Fatalf("normalizeListenerProtocol(%q) produced type %q, want %q", spec.Scheme, l.Type, wantType)
		}
		if l.Protocol != spec.Scheme {
			t.Fatalf("normalizeListenerProtocol(%q) left protocol %q", spec.Scheme, l.Protocol)
		}
	}

	// The reverse direction: anything validation accepts must be in the registry.
	for scheme := range bindableSchemes {
		if !seen[scheme] {
			t.Fatalf("bindableSchemes accepts %q but the registry does not describe it", scheme)
		}
	}
}

// TestEveryAgentTransportIsReachable closes the loop with the payload builder: a
// transport it can bake into an implant must be carried by a listener the server can bind
// or declared as a server-level setting, otherwise the operator builds an agent that has
// nowhere to call home.
func TestEveryAgentTransportIsReachable(t *testing.T) {
	for transport := range implantC2Schemes {
		if _, ok := transportCarriedBy(transport); ok {
			continue
		}
		if where, ok := serverLevelTransports[transport]; ok {
			if strings.TrimSpace(where) == "" {
				t.Fatalf("server-level transport %q has no explanation", transport)
			}
			continue
		}
		t.Fatalf("agent transport %q is offered by the payload builder but no listener carries it (registry or server-level setting)", transport)
	}
}

// TestListenerSchemeHintListsEveryType keeps the error message honest: it is generated
// from the registry, and this test fails if that stops being true.
func TestListenerSchemeHintListsEveryType(t *testing.T) {
	hint := listenerSchemeHint("carrier-pigeon")
	for _, spec := range ListenerTypes() {
		if !strings.Contains(hint, spec.Scheme) {
			t.Fatalf("hint %q does not mention %q", hint, spec.Scheme)
		}
	}
	// The three "ride another listener / server setting" cases keep their own guidance.
	for scheme, want := range map[string]string{
		"wss":  "HTTPS listener",
		"smb":  "server.smb_enabled",
		"grpc": "server.grpc_addr",
	} {
		if got := listenerSchemeHint(scheme); !strings.Contains(got, want) {
			t.Fatalf("hint for %q = %q, want it to mention %q", scheme, got, want)
		}
	}
}

// listenerTypeTestRouter wires only the listener routes with admin or non-admin identity.
func listenerTypeTestRouter(s *Server, projectTypo map[string]bool) *gin.Engine {
	router := gin.New()
	auth := router.Group("/")
	auth.Use(func(c *gin.Context) {
		c.Set("user", "listener-viewer")
		if projectTypo[db.PermListenersRead] {
			c.Set("user_role", db.RoleAdmin)
		} else {
			c.Set("user_role", "non-admin")
		}
		c.Set("user_id", uint(2))
		c.Set(middleware.TenantIDContextKey, uint(1))
	})
	s.registerListenerRoutes(auth)
	return router
}

// TestListenerTypesEndpointRequiresListenersRead pins the permission and the payload: the
// console discovers the transports from here, and a role that cannot read listeners must
// not be able to enumerate the server's transport surface.
func TestListenerTypesEndpointRequiresListenersRead(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := mustTenantServer(t)

	w := httptest.NewRecorder()
	router := listenerTypeTestRouter(s, map[string]bool{db.PermListenersRead: true})
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/listener-types", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("listener-types as a listener reader = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if !strings.Contains(body, `"scheme":"quic"`) || !strings.Contains(body, `"scheme":"dns"`) {
		t.Fatalf("payload is missing registry entries:\n%s", body)
	}
	if !strings.Contains(body, `"server_level"`) || !strings.Contains(body, `"grpc"`) {
		t.Fatalf("payload does not explain the server-level transports:\n%s", body)
	}

	w = httptest.NewRecorder()
	router = listenerTypeTestRouter(s, map[string]bool{db.PermAgentsRead: true})
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/listener-types", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("listener-types as an agents-only role = %d, want 403", w.Code)
	}
}
