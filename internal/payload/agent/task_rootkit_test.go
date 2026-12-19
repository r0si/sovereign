package main

// Tests for the P4 kernel rootkit task parsers (pure functions; any host).

import (
	"encoding/base64"
	"testing"
)

func TestRootkitLoadParse(t *testing.T) {
	path, svc, err := parseRootkitLoadCommand(`C:\Temp\rootkit.sys`)
	if err != nil || path != `C:\Temp\rootkit.sys` || svc != rootkitDefaultServiceName {
		t.Fatalf("parse = %q %q %v", path, svc, err)
	}
	path, svc, err = parseRootkitLoadCommand(`C:\Temp\rk.sys|MyRk_1`)
	if err != nil || svc != "MyRk_1" {
		t.Fatalf("parse svc = %q %q %v", path, svc, err)
	}
	for _, bad := range []string{"", `C:\Temp\rootkit.dll`, `C:\a|b|c`, `..\rk.sys|bad name`, `C:\x\y.sys|svc|extra`} {
		if _, _, err := parseRootkitLoadCommand(bad); err == nil {
			t.Errorf("rootkit_load(%q) must be rejected", bad)
		}
	}
}

func TestRootkitUnloadParse(t *testing.T) {
	svc, err := parseRootkitUnloadCommand("")
	if err != nil || svc != rootkitDefaultServiceName {
		t.Fatalf("default unload = %q %v", svc, err)
	}
	if svc, err := parseRootkitUnloadCommand("SovereignRootkit"); err != nil || svc != "SovereignRootkit" {
		t.Fatalf("unload = %q %v", svc, err)
	}
	if _, err := parseRootkitUnloadCommand("bad name"); err == nil {
		t.Fatal("bad service name must be rejected")
	}
}

func TestRootkitHideParseKinds(t *testing.T) {
	cases := []struct{ kind, target string }{
		{"file", `C:\secret\payload.bin`},
		{"dir", `C:\secret`},
		{"process", "zshell-agent.exe"},
		{"regkey", `HKLM\Software\Test`},
		{"regvalue", `HKCU\Software\Test\Value`},
	}
	for _, c := range cases {
		kind, target, err := parseRootkitHideCommand(c.kind + "|" + c.target)
		if err != nil || kind != c.kind || target != c.target {
			t.Errorf("parse %s|%s = %q %q %v", c.kind, c.target, kind, target, err)
		}
	}
	for _, bad := range []string{
		"", "file", "bogus|C:\\x", "file|", "file|C:\\a*b",
		"process|C:\\x\\a.exe", "process|..", "regkey|C:\\x", "regkey|HKXX\\x",
		"regvalue|HKLM\\OnlyKey", "file|C:\\x\n", "file|C:\\x|extra",
	} {
		if _, _, err := parseRootkitHideCommand(bad); err == nil {
			t.Errorf("rootkit hide %q must be rejected", bad)
		}
	}
}

func TestRootkitProtectParse(t *testing.T) {
	if name, err := parseRootkitProtectCommand("zshell-agent.exe"); err != nil || name != "zshell-agent.exe" {
		t.Fatalf("protect = %q %v", name, err)
	}
	for _, bad := range []string{"", `C:\dir\a.exe`, "a/b.exe", "..", "x|y.exe", "bad name"} {
		if _, err := parseRootkitProtectCommand(bad); err == nil {
			t.Errorf("protect %q must be rejected", bad)
		}
	}
}

func TestRootkitInjectParse(t *testing.T) {
	code := []byte{0x90, 0xC3}
	pid, sc, err := parseRootkitInjectCommand("1234", base64.StdEncoding.EncodeToString(code))
	if err != nil || pid != 1234 || len(sc) != 2 {
		t.Fatalf("inject parse = %d %x %v", pid, sc, err)
	}
	for _, c := range []struct{ cmd, data string }{
		{"0", "AA=="}, {"abc", "AA=="}, {"-5", "AA=="}, {"1234", ""}, {"1234", "not-base64!!"},
		{"1234", base64.StdEncoding.EncodeToString(make([]byte, rootkitMaxShellcode+1))},
	} {
		if _, _, err := parseRootkitInjectCommand(c.cmd, c.data); err == nil {
			t.Errorf("inject(%q, %q) must be rejected", c.cmd, c.data)
		}
	}
}
