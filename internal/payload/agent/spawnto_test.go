//go:build linux || windows || darwin
// +build linux windows darwin

package main

import "testing"

// resetSpawnState keeps these tests independent of each other and of the order
// they run in: the state is package-level and a leaked value would make a later
// assertion pass for the wrong reason.
func resetSpawnState(t *testing.T) {
	t.Helper()
	setSpawnTo("")
	setArgue("")
	t.Cleanup(func() {
		setSpawnTo("")
		setArgue("")
	})
}

func TestSpawnTargetOrDefaultPrecedence(t *testing.T) {
	resetSpawnState(t)

	if got := spawnTargetOrDefault(""); got != "" {
		t.Fatalf("unset session must yield empty, got %q", got)
	}

	setSpawnTo("notepad.exe")
	if got := spawnTargetOrDefault(""); got != "notepad.exe" {
		t.Fatalf("session default ignored: %q", got)
	}
	// A per-task target always wins over the session default.
	if got := spawnTargetOrDefault("rundll32.exe"); got != "rundll32.exe" {
		t.Fatalf("per-task target must win, got %q", got)
	}
	// Whitespace-only arguments are not targets.
	if got := spawnTargetOrDefault("   "); got != "notepad.exe" {
		t.Fatalf("blank per-task target must fall back to the session value, got %q", got)
	}
}

func TestSetSpawnToClearsOnKeywords(t *testing.T) {
	resetSpawnState(t)
	setSpawnTo("notepad.exe")

	for _, keyword := range []string{"clear", "CLEAR", "reset", "-"} {
		setSpawnTo("notepad.exe")
		var res TaskResult
		handleSetSpawnTo(Task{Command: keyword}, &res)
		if got := spawnTargetOrDefault(""); got != "" {
			t.Fatalf("%q did not clear the session value: %q", keyword, got)
		}
		if res.Output != "spawnto cleared (random benign host per call)" {
			t.Fatalf("%q output = %q", keyword, res.Output)
		}
	}

	// Empty is a read, not a clear.
	setSpawnTo("notepad.exe")
	var res TaskResult
	handleSetSpawnTo(Task{}, &res)
	if res.Output != "spawnto: notepad.exe" {
		t.Fatalf("read output = %q", res.Output)
	}
	if got := spawnTargetOrDefault(""); got != "notepad.exe" {
		t.Fatalf("empty command cleared the value: %q", got)
	}
}

func TestDecaySpawnHostsPutsPrimaryFirstAndDedupes(t *testing.T) {
	pool := []string{"rundll32.exe", "dllhost.exe", "svchost.exe"}

	// No primary: the pool is returned untouched.
	if got := decaySpawnHosts("", pool); len(got) != len(pool) || got[0] != pool[0] {
		t.Fatalf("unset primary changed the pool: %v", got)
	}

	// A primary already in the pool moves to the front and appears once.
	got := decaySpawnHosts("dllhost.exe", pool)
	want := []string{"dllhost.exe", "rundll32.exe", "svchost.exe"}
	if len(got) != len(want) {
		t.Fatalf("len = %d, want %d: %v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}

	// An unknown primary is prepended, not substituted.
	got = decaySpawnHosts("notepad.exe", pool)
	if len(got) != len(pool)+1 || got[0] != "notepad.exe" {
		t.Fatalf("unknown primary must be prepended: %v", got)
	}
}

func TestArgueRoundTrip(t *testing.T) {
	resetSpawnState(t)

	if got := currentArgue(); got != "" {
		t.Fatalf("unset argue = %q", got)
	}

	var res TaskResult
	handleSetArgue(Task{Command: "cmd.exe /c echo hi"}, &res)
	if res.Output != "argue set to: cmd.exe /c echo hi" {
		t.Fatalf("set output = %q", res.Output)
	}
	if got := currentArgue(); got != "cmd.exe /c echo hi" {
		t.Fatalf("stored argue = %q", got)
	}

	// Empty is a read.
	res = TaskResult{}
	handleSetArgue(Task{}, &res)
	if res.Output != "argue: cmd.exe /c echo hi" {
		t.Fatalf("read output = %q", res.Output)
	}

	res = TaskResult{}
	handleSetArgue(Task{Command: "clear"}, &res)
	if got := currentArgue(); got != "" {
		t.Fatalf("clear left %q", got)
	}
	if res.Output != "argue cleared" {
		t.Fatalf("clear output = %q", res.Output)
	}
}
