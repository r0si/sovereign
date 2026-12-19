package server

import (
	"sort"
	"strings"
)

// ListenerTypeSpec describes one bindable transport in one place.
//
// Before this registry the knowledge was spread over a bare allowlist
// (`supportedListenerSchemes`), a switch in `normalizeListenerProtocol`, a second
// switch in `startExtraListener`, an error string that hardcoded the supported names, and
// the payload builder's own transport table. Adding a transport meant finding four of
// them, and the error string drifted silently: it still listed the ten schemes after the
// set changed. Everything below is now derived from this table, and the tests compare it
// against the sets that actually enforce or consume it.
type ListenerTypeSpec struct {
	// Scheme is the wire word an operator (and the API) uses to create the listener.
	Scheme string `json:"scheme"`
	// Label is the human name the console shows.
	Label string `json:"label"`
	// Description says what the transport is for, in the operator's terms.
	Description string `json:"description"`
	// DefaultPort is what the console prefills; 0 means the port is not meaningful
	// (ICMP) or comes from elsewhere (UDP picks its own).
	DefaultPort int `json:"default_port"`
	// RequiresTLS is true for the schemes that cannot bind without certificate
	// material, so a form can require the cert fields up front.
	RequiresTLS bool `json:"requires_tls"`
	// Transports are the agent-side transports this listener can carry. These are the
	// words `implantC2Schemes` uses, and the structural test requires every one of them
	// to be carried by a scheme here or declared as a server-level setting.
	Transports []string `json:"transports"`
	// Fields are the listener columns or config keys this type reads, so a client can
	// warn about a field it is about to ignore.
	Fields []string `json:"fields"`
	// Note carries the one thing an operator trips over when they pick this type.
	Note string `json:"note,omitempty"`
}

// listenerTypes is the registry. Order here is irrelevant: ListenerTypes sorts by scheme
// so the API answer is stable.
var listenerTypes = []ListenerTypeSpec{
	{
		Scheme:      "http",
		Label:       "HTTP",
		Description: "Plain HTTP beacon traffic; also carries WebSocket (ws) beacons.",
		DefaultPort: 8000,
		Transports:  []string{"http", "ws"},
		Note:        "Beacon URIs come from the malleable profile; the default is /api/v1/collect.",
	},
	{
		Scheme:      "https",
		Label:       "HTTPS",
		Description: "TLS-wrapped HTTP beacon traffic; also carries wss and mutual-TLS beacons.",
		DefaultPort: 443,
		RequiresTLS: true,
		Transports:  []string{"https", "wss", "mtls"},
		Fields:      []string{"client_ca_file", "require_client_cert", "min_tls_version"},
		Note:        "Per-listener TLS knobs can only strengthen server.client_ca_file / require_client_cert, never relax them.",
	},
	{
		Scheme:      "h2c",
		Label:       "HTTP/2 (cleartext)",
		Description: "Cleartext HTTP/2 listener; carries h2c beacons and gRPC-shaped traffic.",
		DefaultPort: 8080,
		Transports:  []string{"h2c"},
	},
	{
		Scheme:      "tcp",
		Label:       "TCP",
		Description: "Raw TCP stream carrying the framed beacon protocol.",
		DefaultPort: 4444,
		Transports:  []string{"tcp"},
	},
	{
		Scheme:      "tls",
		Label:       "TLS over TCP",
		Description: "TLS-wrapped TCP stream; the transport for mtls and tls beacons without HTTP framing.",
		DefaultPort: 4443,
		RequiresTLS: true,
		Transports:  []string{"tls", "mtls"},
		Fields:      []string{"client_ca_file", "require_client_cert", "min_tls_version"},
	},
	{
		Scheme:      "udp",
		Label:       "UDP",
		Description: "Datagram transport for lossy or high-deniability paths.",
		DefaultPort: 0,
		Transports:  []string{"udp"},
	},
	{
		Scheme:      "quic",
		Label:       "QUIC",
		Description: "QUIC (UDP + TLS 1.3) transport.",
		DefaultPort: 4433,
		RequiresTLS: true,
		Transports:  []string{"quic"},
	},
	{
		Scheme:      "dns",
		Label:       "DNS",
		Description: "Tunnel beacons through DNS queries inside an authoritative zone.",
		DefaultPort: 53,
		Transports:  []string{"dns"},
		Fields:      []string{"dns_domain", "dns_listen_addr"},
		Note:        "Needs an authoritative zone you control; server.dns_obscure must match the implant build.",
	},
	{
		Scheme:      "icmp",
		Label:       "ICMP",
		Description: "Beacon over ICMP echo payloads.",
		DefaultPort: 0,
		Transports:  []string{"icmp"},
		Fields:      []string{"icmp_addr"},
		Note:        "Requires raw-socket privilege on the server host.",
	},
	{
		Scheme:      "ssh",
		Label:       "SSH",
		Description: "SSH listener for agents that speak the SSH transport.",
		DefaultPort: 2222,
		Transports:  []string{"ssh"},
		Fields:      []string{"server.ssh_host_key", "server.ssh_user", "server.ssh_key_auth"},
		Note:        "Configured through server.ssh_*; the listener row only supplies host/port.",
	},
	{
		Scheme:      "mqtt",
		Label:       "MQTT",
		Description: "MQTT beacon channel: an embedded broker (or an external broker URL placed in Host) carrying encrypted envelopes on <prefix>/<agent>/up and /down topics.",
		DefaultPort: 1883,
		Transports:  []string{"mqtt"},
		Fields:      []string{"host", "port"},
		Note:        "Embedded mode binds host:port; put an external broker URL (tcp://host:port) in Host to connect out instead.",
	},
}

// serverLevelTransports are agent transports that do NOT ride a listener row: they are
// switched on through server.* settings (server.grpc_addr, server.smb_enabled/smb_pipe)
// because they serve a different role (gRPC ingest, SMB pivoting between beacons). The
// structural test uses this list so "every transport is reachable" stays checkable.
var serverLevelTransports = map[string]string{
	"grpc":  "server.grpc_enabled / server.grpc_addr",
	"grpcs": "server.grpc_enabled / server.grpc_addr (TLS profile)",
	"smb":   "server.smb_enabled / server.smb_pipe",
}

// ListenerTypes returns the registry sorted by scheme. The API and the console both read
// this, so they cannot disagree about what the server can bind.
func ListenerTypes() []ListenerTypeSpec {
	out := make([]ListenerTypeSpec, len(listenerTypes))
	copy(out, listenerTypes)
	sort.Slice(out, func(i, j int) bool { return out[i].Scheme < out[j].Scheme })
	return out
}

// ListenerType looks up one scheme, case-insensitively.
func ListenerType(scheme string) (ListenerTypeSpec, bool) {
	want := strings.ToLower(strings.TrimSpace(scheme))
	for _, spec := range listenerTypes {
		if spec.Scheme == want {
			return spec, true
		}
	}
	return ListenerTypeSpec{}, false
}

// bindableSchemes is derived from the registry: a scheme exists here exactly when the
// server can bind it. Kept as a map because the hot validation path only needs a lookup.
var bindableSchemes = func() map[string]bool {
	m := make(map[string]bool, len(listenerTypes))
	for _, spec := range listenerTypes {
		m[spec.Scheme] = true
	}
	return m
}()

// bindableSchemeList renders the registry as the comma-separated list the error messages
// use, so a new transport appears in the hint without anyone editing a string.
func bindableSchemeList() string {
	sorted := ListenerTypes()
	names := make([]string, 0, len(sorted))
	for _, spec := range sorted {
		names = append(names, spec.Scheme)
	}
	return strings.Join(names, ", ")
}

// transportCarriedBy reports which scheme carries an agent transport, for the payload
// builder's validation ("this transport needs an https listener").
func transportCarriedBy(transport string) (scheme string, ok bool) {
	want := strings.ToLower(strings.TrimSpace(transport))
	for _, spec := range listenerTypes {
		for _, t := range spec.Transports {
			if t == want {
				return spec.Scheme, true
			}
		}
	}
	return "", false
}
