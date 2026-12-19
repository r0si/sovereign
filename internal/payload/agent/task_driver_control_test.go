package main

// Tests for the P4 BYOVD control-plane parsers (pure functions; any host).

import "testing"

func TestDriverIoctlParseAcceptsDeviceAndHexInput(t *testing.T) {
	req, err := parseDriverIoctlCommand(`\\.\SovereignDrv|0x222004|00`, "")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if req.Device != `\\.\SovereignDrv` || req.IOCTL != 0x222004 || len(req.Input) != 1 || req.Input[0] != 0 || req.OutputSize != 1024 {
		t.Fatalf("unexpected parse: %+v", req)
	}
	// decimal ioctl and no input ("-"), custom output size
	req, err = parseDriverIoctlCommand(`\Device\MyDrv|3052|-`, "2048")
	if err != nil {
		t.Fatalf("parse decimal: %v", err)
	}
	if req.IOCTL != 3052 || len(req.Input) != 0 || req.OutputSize != 2048 {
		t.Fatalf("unexpected parse2: %+v", req)
	}
	if _, err := parseDriverIoctlCommand(`\\.\SovereignDrv|0x222004|0xDEADBEEF`, ""); err != nil {
		t.Fatalf("hex input with 0x prefix rejected: %v", err)
	}
}

func TestDriverIoctlParseRejectsBadInput(t *testing.T) {
	for _, c := range []struct{ cmd, data string }{
		{"", ""},
		{"no-sep", ""},
		{`C:\file|0x1|`, ""},
		{`\\.\PhysicalDrive0|0x1|`, ""},
		{`\\.\SovereignDrv|0|`, ""},
		{`\\.\SovereignDrv|not-a-number|`, ""},
		{`\\.\SovereignDrv|0x222004|ZZ`, ""},
		{`\\.\SovereignDrv|0x222004|`, "0"},
		{`\\.\SovereignDrv|0x222004|`, "999999"},
		{`\\.\SovereignDrv|0x222004|`, "abc"},
		{`\\.\Sovereign Drv|0x222004|`, ""},
	} {
		if _, err := parseDriverIoctlCommand(c.cmd, c.data); err == nil {
			t.Errorf("driver_ioctl(%q, %q) must be rejected", c.cmd, c.data)
		}
	}
}

func TestDriverUnloadParseServiceName(t *testing.T) {
	name, err := parseDriverUnloadCommand("  sovereigndrv  ")
	if err != nil || name != "sovereigndrv" {
		t.Fatalf("parse = %q, %v", name, err)
	}
	for _, bad := range []string{"", "bad name", "svc|evil", "a/b", "..", "x;y", "name\r\n"} {
		if _, err := parseDriverUnloadCommand(bad); err == nil {
			t.Errorf("service %q must be rejected", bad)
		}
	}
}
