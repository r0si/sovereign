package main

import (
	"strings"
	"testing"
)

func TestParseServiceManageCommand(t *testing.T) {
	ok := []struct {
		cmd, action, service, startType, bin string
	}{
		{"start|Spooler", "start", "Spooler", "", ""},
		{"stop|wuauserv", "stop", "wuauserv", "", ""},
		{"restart|ssh.service", "restart", "ssh.service", "", ""},
		{"config|Spooler|demand|", "config", "Spooler", "demand", ""},
		{"config|wsearch|delayed|C:\\Program Files\\App\\svc.exe", "config", "wsearch", "delayed", "C:\\Program Files\\App\\svc.exe"},
		{`config|wsearch||\??\C:\app.sys`, "config", "wsearch", "", `\??\C:\app.sys`},
		{"delete|oldservice", "delete", "oldservice", "", ""},
	}
	for _, tc := range ok {
		action, service, startType, bin, err := parseServiceManageCommand(tc.cmd)
		if err != nil {
			t.Fatalf("%q: unexpected error %v", tc.cmd, err)
		}
		if action != tc.action || service != tc.service || startType != tc.startType || bin != tc.bin {
			t.Fatalf("%q: got (%q,%q,%q,%q) want (%q,%q,%q,%q)", tc.cmd, action, service, startType, bin, tc.action, tc.service, tc.startType, tc.bin)
		}
	}
	bad := []string{
		"", "start", "explode|Spooler", "start|", "start|bad name", "start|..\\..\\x", "start|a|b",
		"config|Spooler", "config|Spooler|weird", "config|Spooler|auto|relative.exe",
		"config|Spooler|auto|C:\\x\x00y", "start|Spooler|extra|fields|more",
	}
	for _, cmd := range bad {
		if _, _, _, _, err := parseServiceManageCommand(cmd); err == nil {
			t.Errorf("%q: expected error", cmd)
		}
	}
}

func TestHostsAddRemove(t *testing.T) {
	base := "127.0.0.1 localhost\n# comment\n10.0.0.5 intranet.corp.local alias\n"
	updated, added := hostsAppendLine(base, "10.0.0.9", "files.corp.local")
	if !added {
		t.Fatal("new mapping was not added")
	}
	if !strings.Contains(updated, "10.0.0.9 files.corp.local\n") {
		t.Fatalf("updated content missing mapping: %q", updated)
	}
	if _, again := hostsAppendLine(updated, "10.0.0.9", "files.corp.local"); again {
		t.Fatal("duplicate mapping must not be added twice")
	}
	// Existing bytes intact.
	if !strings.HasPrefix(updated, base) {
		t.Fatalf("prepend changed existing content: %q", updated)
	}
	// Removal only touches matching lines; comments and other mappings stay.
	removedContent, removed := hostsRemoveMatches(updated, "INTRANET.corp.local", "")
	if len(removed) != 1 || !strings.Contains(removed[0], "10.0.0.5") {
		t.Fatalf("removed = %v", removed)
	}
	if strings.Contains(removedContent, "intranet.corp.local") || !strings.Contains(removedContent, "# comment") || !strings.Contains(removedContent, "files.corp.local") {
		t.Fatalf("bad removal result: %q", removedContent)
	}
	// IP-narrowed removal.
	_, narrowed := hostsRemoveMatches(updated, "intranet.corp.local", "10.9.9.9")
	if len(narrowed) != 0 {
		t.Fatalf("wrong IP should not match: %v", narrowed)
	}
	// Validate add/remove command parsing.
	if ip, host, err := parseHostsAddCommand("10.0.0.9|files.corp.local"); err != nil || ip != "10.0.0.9" || host != "files.corp.local" {
		t.Fatalf("parse add: %v %q %q", err, ip, host)
	}
	for _, cmd := range []string{"10.0.0.9", "not-an-ip|ok.host", "10.0.0.9|bad host", "10.0.0.9|evil\n127.0.0.1", "10.0.0.9|ok|extra"} {
		if _, _, err := parseHostsAddCommand(cmd); err == nil {
			t.Errorf("hosts_add %q: expected error", cmd)
		}
	}
	if _, _, err := parseHostsRemoveCommand("ok.host|10.0.0.9"); err != nil {
		t.Fatalf("valid remove command rejected: %v", err)
	}
	if _, _, err := parseHostsRemoveCommand("ok.host|not-ip"); err == nil {
		t.Error("invalid remove IP accepted")
	}
}

func TestHostsRemoveNoTrailingNewline(t *testing.T) {
	out, removed := hostsRemoveMatches("1.1.1.1 keep.me", "keep.me", "")
	if len(removed) != 1 || out != "" {
		t.Fatalf("out=%q removed=%v", out, removed)
	}
	// CRLF file preserves CRLF on append.
	crlf := "127.0.0.1 localhost\r\n"
	out2, _ := hostsAppendLine(crlf, "10.0.0.9", "x.local")
	if !strings.HasSuffix(out2, "x.local\r\n") {
		t.Fatalf("CRLF not preserved: %q", out2)
	}
}

func TestParseRegListPathAndOptions(t *testing.T) {
	root, path, err := parseRegListPath(`HKLM\Software\Microsoft\Windows`)
	if err != nil || root != "HKLM" || path != `Software\Microsoft\Windows` {
		t.Fatalf("got %q %q %v", root, path, err)
	}
	if root, path, err = parseRegListPath("HKEY_CURRENT_USER"); err != nil || root != "HKCU" || path != "" {
		t.Fatalf("hive-only path: %q %q %v", root, path, err)
	}
	for _, bad := range []string{"", "HKXX\\x", "HKLM\\a\x00b"} {
		if _, _, err := parseRegListPath(bad); err == nil {
			t.Errorf("path %q: expected error", bad)
		}
	}
	d, m, v, err := parseRegListOptions("")
	if err != nil || d != 0 || m != 200 || !v {
		t.Fatalf("defaults: %d %d %v %v", d, m, v, err)
	}
	d, m, v, err = parseRegListOptions(`{"depth":2,"max_entries":50,"values":false}`)
	if err != nil || d != 2 || m != 50 || v {
		t.Fatalf("json opts: %d %d %v %v", d, m, v, err)
	}
	d, m, v, err = parseRegListOptions("depth=3,max_entries=10,values=0")
	if err != nil || d != 3 || m != 10 || v {
		t.Fatalf("csv opts: %d %d %v %v", d, m, v, err)
	}
	for _, bad := range []string{"depth=4", "depth=-1", "max_entries=0", "max_entries=1001", "nonsense"} {
		if _, _, _, err := parseRegListOptions(bad); err == nil {
			t.Errorf("options %q: expected error", bad)
		}
	}
}

func TestSysadminRegistryWiring(t *testing.T) {
	for _, typ := range []string{
		"service_manage", "proxy_set", "proxy_clear", "hosts_get", "hosts_add", "hosts_remove",
		"reg_list", "lock_screen", "logoff", "sleep", "hibernate",
	} {
		if taskHandlers[typ] == nil {
			t.Errorf("task type %q not registered in taskHandlers", typ)
		}
	}
	if taskHandlers["remote_message"] == nil {
		t.Error("remote_message (core) not registered")
	}
}
