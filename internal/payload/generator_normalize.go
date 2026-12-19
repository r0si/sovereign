package payload

// NormalizeImplantConfig fills build defaults and clamps operator-supplied
// beacon timing before the implant config is embedded in a binary.
func NormalizeImplantConfig(cfg *ImplantConfig, dataDir string) {
	if cfg.C2URL == "" {
		cfg.C2URL = "http://127.0.0.1:8080"
	}
	if cfg.Protocol == "" {
		cfg.Protocol = "http"
	}
	// Win7Compat forces the light profile: fewer dependencies to repin for
	// the go1.20 line, and grpc/quic never worked on those targets anyway.
	if cfg.Win7Compat {
		cfg.Slim = true
	}
	if cfg.BeaconURI == "" {
		cfg.BeaconURI = defaultBeaconURI
	}
	if cfg.Method == "" {
		cfg.Method = "POST"
	}
	// WebSocket builds must hit the server's WS upgrade path: the HTTP beacon
	// route is never upgraded, so a WSS build that keeps the default HTTP URI
	// would fail every handshake and silently slide back to HTTPS POST. Map
	// the default here (agent-side aliasing covers config_push overrides).
	if cfg.BeaconTransport == "wss" && cfg.BeaconURI == defaultBeaconURI {
		cfg.BeaconURI = defaultWSBeaconURI
	}
	// Working-hours window: explicit per-build form > server default
	// (implant.default_working_*).
	if cfg.WorkingStart == "" {
		cfg.WorkingStart = cfg.DefaultWorkingStart
	}
	if cfg.WorkingEnd == "" {
		cfg.WorkingEnd = cfg.DefaultWorkingEnd
	}
	if cfg.WorkingTZ == "" {
		cfg.WorkingTZ = cfg.DefaultWorkingTZ
	}
	// Startup delay window: sanitize (negatives off, cap 600s, min<=max).
	if cfg.StartDelayMin < 0 {
		cfg.StartDelayMin = 0
	}
	if cfg.StartDelayMax < 0 {
		cfg.StartDelayMax = 0
	}
	if cfg.StartDelayMin > 600 {
		cfg.StartDelayMin = 600
	}
	if cfg.StartDelayMax > 600 {
		cfg.StartDelayMax = 600
	}
	if cfg.StartDelayMax > 0 && cfg.StartDelayMin > cfg.StartDelayMax {
		cfg.StartDelayMin = cfg.StartDelayMax
	}
	if cfg.Interval < 0 {
		cfg.Interval = 5
	}
	if cfg.Jitter == 0 {
		cfg.Jitter = 20
	}
	cfg.Interval, cfg.Jitter = clampBeaconTiming(cfg.Interval, cfg.Jitter)
	if cfg.UserAgent == "" {
		cfg.UserAgent = defaultWindowsUA
	}
	// Body-length jitter is bounded so the padded frame can never trip the
	// server's raw-body size guards (padding is stripped before envelope
	// decode, but the transport-level limit is checked on the raw bytes).
	if cfg.ContentLengthJitter < 0 {
		cfg.ContentLengthJitter = 0
	}
	if cfg.ContentLengthJitter > 4096 {
		cfg.ContentLengthJitter = 4096
	}
}

// clampBeaconTiming bounds interval/jitter to sane ranges so a misconfigured
// value can never produce a negative sleep that would panic time.NewTimer or
// trigger a beacon storm. Jitter is clamped to [0,100]% and interval to
// [1,86400]s.
func clampBeaconTiming(interval, jitter int) (int, int) {
	if jitter < 0 {
		jitter = 0
	}
	if jitter > 100 {
		jitter = 100
	}
	if interval < 1 {
		interval = 1
	}
	if interval > 86400 {
		interval = 86400
	}
	return interval, jitter
}
