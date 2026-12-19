package main

// Tests for the P3 Defender exclusion parser (pure validation shared by both
// platforms).

import "testing"

func TestDefenderExcludeParseAcceptsPathAndProcess(t *testing.T) {
	kind, value, err := parseDefenderExcludeCommand(`path|C:\ProgramData\zshell`)
	if err != nil || kind != "path" || value != `C:\ProgramData\zshell` {
		t.Fatalf("path parse = %q %q %v", kind, value, err)
	}
	kind, value, err = parseDefenderExcludeCommand("process|tool.exe")
	if err != nil || kind != "process" || value != "tool.exe" {
		t.Fatalf("process parse = %q %q %v", kind, value, err)
	}
	// A bare value is treated as a path.
	kind, value, err = parseDefenderExcludeCommand(`C:\Temp`)
	if err != nil || kind != "path" || value != `C:\Temp` {
		t.Fatalf("bare parse = %q %q %v", kind, value, err)
	}
	// A full path to an executable is accepted for kind=process.
	if _, _, err := parseDefenderExcludeCommand(`process|C:\Tools\agent.exe`); err != nil {
		t.Fatalf("full process path rejected: %v", err)
	}
}

func TestDefenderExcludeParseRejectsInjection(t *testing.T) {
	for _, cmd := range []string{
		"",
		"bogus|C:\\x",
		"path|",
		"path|C:\\x|extra",
		"path|C:\\x; calc",
		"path|C:\\x`calc`",
		"path|C:\\x$(calc)",
		"path|C:\\x\"y",
		"path|C:\\x\ny",
		"process|not-an-exe",
		"process|run*.exe",
		"process|C:\\a\\b:\\c.exe",
	} {
		if _, _, err := parseDefenderExcludeCommand(cmd); err == nil {
			t.Errorf("command %q must be rejected", cmd)
		}
	}
}
