package main

// Pure-function tests for the uac_bypass method registry. The registry is
// platform-neutral so these run on every CI runner; only the Windows build
// executes the methods themselves.

import (
	"strings"
	"testing"
)

func TestUACMethodRegistryNamesAreUniqueAndNormalized(t *testing.T) {
	seen := map[string]bool{}
	for _, spec := range uacMethodRegistry {
		if spec.Name == "" || spec.Name != strings.ToLower(spec.Name) || strings.TrimSpace(spec.Name) != spec.Name {
			t.Errorf("method name %q is not a normalized lower-case token", spec.Name)
		}
		if seen[spec.Name] {
			t.Errorf("duplicate method %q in registry", spec.Name)
		}
		seen[spec.Name] = true
	}
}

func TestUACMethodRegistryCoversTheServerWhitelist(t *testing.T) {
	// Must match internal/server/commands_privesc.go uacBypassMethods; the
	// server refuses anything outside it, the agent refuses anything outside
	// this registry. Drift in either direction makes a method unusable.
	for _, want := range []string{"eventvwr", "fodhelper", "computerdefaults", "sdclt", "cmstp", "cmstplua", "wsreset", "disk_cleanup", "wusa"} {
		if _, ok := lookupUACMethod(want); !ok {
			t.Errorf("registry is missing method %q", want)
		}
	}
	if len(uacMethodRegistry) != 9 {
		t.Errorf("registry has %d methods, want 9", len(uacMethodRegistry))
	}
}

func TestUACMethodAvailabilityByBuild(t *testing.T) {
	cases := []struct {
		method string
		build  uint32
		want   bool
	}{
		// Windows 7: the auto-elevated hijacks work, the Windows 10 ms-settings
		// family does not exist yet.
		{"eventvwr", 7600, true},
		{"cmstp", 7601, true},
		{"cmstplua", 7600, true},
		{"fodhelper", 7600, false},
		{"computerdefaults", 7600, false},
		{"wsreset", 7600, false},
		{"disk_cleanup", 7600, false},
		// Windows 8.1: DiskCleanup appears; eventvwr still works.
		{"eventvwr", 9600, true},
		{"disk_cleanup", 9600, true},
		{"fodhelper", 9600, false},
		// Windows 10 1507/1511: fodhelper, sdclt, eventvwr, cmstplua work.
		{"eventvwr", 10240, true},
		{"fodhelper", 10240, true},
		{"sdclt", 10240, true},
		{"cmstplua", 10240, true},
		{"computerdefaults", 10240, false},
		{"wsreset", 10240, false},
		// Windows 10 1607 (14393): sdclt is still inside its range; the
		// computerdefaults / wsreset hijacks are RS4 (17134) and later.
		{"computerdefaults", 14393, false},
		{"wsreset", 14393, false},
		{"sdclt", 14393, true},
		// Windows 10 1703 (15063): eventvwr is documented fixed (15031); sdclt
		// is fixed later (16215) so it still works at 15063.
		{"eventvwr", 15063, false},
		{"sdclt", 15063, true},
		{"fodhelper", 15063, true},
		// Windows 10 1709 (16299): sdclt is now fixed too.
		{"eventvwr", 16299, false},
		{"sdclt", 16299, false},
		// Windows 10 1803 (17134): computerdefaults and wsreset appear.
		{"computerdefaults", 17134, true},
		{"wsreset", 17134, true},
		// Windows 10 1809 (17763): wsreset works.
		{"wsreset", 17763, true},
		// Windows 10 22H2 (19045): everything documented as unfixed still works.
		{"wsreset", 19045, true},
		{"fodhelper", 19045, true},
		{"computerdefaults", 19045, true},
		{"disk_cleanup", 19045, true},
		{"cmstplua", 19045, true},
		// Windows 11 21H2 (22000): wsreset is documented fixed.
		{"wsreset", 22000, false},
		{"wsreset", 22631, false},
		{"fodhelper", 22631, true},
		{"disk_cleanup", 22631, true},
		// Windows 11 24H2 (26100): cmstplua stays documented unfixed.
		{"cmstplua", 26100, true},
		{"fodhelper", 26100, true},
		// Build 0 (RtlGetVersion failed) skips the version gate.
		{"eventvwr", 0, true},
		{"wsreset", 0, true},
		{"wusa", 0, false},
	}
	for _, tc := range cases {
		spec, ok := lookupUACMethod(tc.method)
		if !ok {
			t.Fatalf("method %q missing from registry", tc.method)
		}
		got, reason := uacMethodAvailability(spec, tc.build)
		if got != tc.want {
			t.Errorf("%s on build %d: available=%v, want %v (reason=%q)", tc.method, tc.build, got, tc.want, reason)
		}
		if !got && reason == "" {
			t.Errorf("%s on build %d: unavailable but no reason given", tc.method, tc.build)
		}
	}
}

func TestUACMethodPlanRejectsUnknownUnimplementedAndOutOfRange(t *testing.T) {
	// Unknown name: error names the available methods for the build.
	if _, err := uacMethodPlan("teleport", 19045); err == nil {
		t.Fatal("unknown method accepted")
	} else if !strings.Contains(err.Error(), "unknown method") || !strings.Contains(err.Error(), "disk_cleanup") {
		t.Errorf("unknown method error = %q, want unknown + available list", err.Error())
	}
	// wusa is deliberately present but not implemented: the error explains why
	// instead of claiming the method is unknown.
	_, err := uacMethodPlan("wusa", 19045)
	if err == nil || !strings.Contains(err.Error(), "not implemented") || !strings.Contains(err.Error(), "10147") {
		t.Errorf("wusa error = %v, want not implemented + fixed build 10147", err)
	}
	// Out-of-range methods carry the concrete build numbers.
	if _, err := uacMethodPlan("wsreset", 22631); err == nil || !strings.Contains(err.Error(), "22000") || !strings.Contains(err.Error(), "22631") {
		t.Errorf("wsreset on Win11 error = %v, want fixed build 22000 vs current 22631", err)
	}
	if _, err := uacMethodPlan("eventvwr", 15063); err == nil || !strings.Contains(err.Error(), "15031") {
		t.Errorf("eventvwr on 15063 error = %v, want fixed build 15031", err)
	}
	if _, err := uacMethodPlan("fodhelper", 7600); err == nil || !strings.Contains(err.Error(), "10240") {
		t.Errorf("fodhelper on Win7 error = %v, want minimum build 10240", err)
	}
	// Normalization: mixed case and surrounding space resolve to the canonical row.
	spec, err := uacMethodPlan("  CMSTPLUA ", 19045)
	if err != nil || spec.Name != "cmstplua" {
		t.Errorf("mixed-case cmstplua: spec=%q err=%v", spec.Name, err)
	}
	// A working method returns its spec and no error.
	spec, err = uacMethodPlan("disk_cleanup", 19045)
	if err != nil || spec.Name != "disk_cleanup" {
		t.Errorf("disk_cleanup on 19045: spec=%q err=%v", spec.Name, err)
	}
}

func TestUACAvailableMethodNamesByBuild(t *testing.T) {
	win7 := strings.Join(uacAvailableMethodNames(7600), ",")
	for _, absent := range []string{"fodhelper", "computerdefaults", "sdclt", "wsreset", "disk_cleanup", "wusa"} {
		if strings.Contains(win7, absent) {
			t.Errorf("Windows 7 available list %q must not include %s", win7, absent)
		}
	}
	for _, present := range []string{"eventvwr", "cmstp", "cmstplua"} {
		if !strings.Contains(win7, present) {
			t.Errorf("Windows 7 available list %q must include %s", win7, present)
		}
	}
	win10 := strings.Join(uacAvailableMethodNames(19045), ",")
	for _, want := range []string{"fodhelper", "computerdefaults", "cmstp", "cmstplua", "wsreset", "disk_cleanup"} {
		if !strings.Contains(win10, want) {
			t.Errorf("Windows 10 22H2 available list %q must include %s", win10, want)
		}
	}
	for _, gone := range []string{"eventvwr", "sdclt", "wusa"} {
		if strings.Contains(win10, gone) {
			t.Errorf("Windows 10 22H2 available list %q must not include %s", win10, gone)
		}
	}
	win11 := strings.Join(uacAvailableMethodNames(26100), ",")
	for _, gone := range []string{"eventvwr", "sdclt", "wsreset"} {
		if strings.Contains(win11, gone) {
			t.Errorf("Windows 11 24H2 available list %q must not include fixed method %s", win11, gone)
		}
	}
	for _, still := range []string{"fodhelper", "computerdefaults", "cmstplua", "disk_cleanup"} {
		if !strings.Contains(win11, still) {
			t.Errorf("Windows 11 24H2 available list %q must include %s", win11, still)
		}
	}
}

func TestUACDiskCleanupEnvValueQuoting(t *testing.T) {
	// UACME #34: quote the payload so the task runs it; from Windows 10 21H2
	// (19044) on, the leading quote is dropped because Task Scheduler strips it.
	if got := uacDiskCleanupEnvValue(`C:\payload.exe`, 19041); got != `"C:\payload.exe"` {
		t.Errorf("pre-21H2 value = %q, want quoted", got)
	}
	if got := uacDiskCleanupEnvValue(`C:\payload.exe`, 19044); got != `C:\payload.exe"` {
		t.Errorf("21H2 value = %q, want leading quote dropped", got)
	}
	if got := uacDiskCleanupEnvValue(`C:\payload.exe`, 26100); got != `C:\payload.exe"` {
		t.Errorf("Win11 value = %q, want leading quote dropped", got)
	}
	// The chosen payload from uacBypass is the agent executable path, which is
	// always a quoted path (no spaces stripped).
	if got := uacDiskCleanupEnvValue(`C:\Program Files\x\agent.exe`, 19045); got != `C:\Program Files\x\agent.exe"` {
		t.Errorf("path with spaces on 21H2+ = %q", got)
	}
}

func TestUACPayloadSafe(t *testing.T) {
	for _, bad := range []string{
		"a\x00b",
		"line1\r\nline2",
		"line1\nline2",
		"line1\rline2",
		strings.Repeat("A", 1025),
	} {
		if err := uacPayloadSafe(bad); err == nil {
			t.Errorf("payload %q accepted, want refusal", bad[:min(len(bad), 20)])
		}
	}
	for _, ok := range []string{
		`C:\ProgramData\x.exe`,
		`"C:\Program Files\App\agent.exe"`,
		`powershell -NoProfile -Command whoami`,
		strings.Repeat("A", 1024),
	} {
		if err := uacPayloadSafe(ok); err != nil {
			t.Errorf("payload %.30q refused: %v", ok, err)
		}
	}
}
