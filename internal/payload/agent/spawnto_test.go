//go:build linux || windows || darwin
// +build linux windows darwin

package main

import (
	"os"
	"strings"
	"testing"
)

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

func TestSpawnImageForPrecedence(t *testing.T) {
	resetSpawnState(t)

	// Nothing set: the platform's historical default survives.
	if got := spawnImageFor("", "rundll32.exe"); got != "rundll32.exe" {
		t.Fatalf("unset spawnImageFor = %q", got)
	}
	// Session spawnto beats the platform default.
	setSpawnTo("notepad.exe")
	if got := spawnImageFor("", "rundll32.exe"); got != "notepad.exe" {
		t.Fatalf("session value ignored by the ladder: %q", got)
	}
	// A per-task target still beats the session value.
	if got := spawnImageFor("dllhost.exe", "rundll32.exe"); got != "dllhost.exe" {
		t.Fatalf("per-task target must win, got %q", got)
	}
	// The session value beats an empty platform default too.
	if got := spawnImageFor("", ""); got != "notepad.exe" {
		t.Fatalf("session value must beat an empty default, got %q", got)
	}
	// With nothing set anywhere, the empty string is a real answer.
	setSpawnTo("")
	if got := spawnImageFor("", ""); got != "" {
		t.Fatalf("empty default = %q", got)
	}
}

// TestSpawnHandlersLeaveTargetEmpty is the regression guard for the defect this
// batch fixed: handleSpawn pre-filled "rundll32.exe" and handleShspawn pre-filled
// an OS path, so spawnProcess — the only place spawnto is read — was handed a
// non-empty target and the session value could never apply. The check reads the
// source because the observable difference needs a real child process.
func TestSpawnHandlersLeaveTargetEmpty(t *testing.T) {
	src, err := os.ReadFile("task_injection.go")
	if err != nil {
		t.Fatalf("read source: %v", err)
	}
	text := string(src)
	for _, forbidden := range []string{`targetExe := "rundll32.exe"`, `targetExe = "/bin/sleep"`, `targetExe = "/usr/bin/yes"`} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("task_injection.go pre-fills a spawn target (%s), which makes the session spawnto unreachable", forbidden)
		}
	}
	for _, fn := range []string{"func handleSpawn(", "func handleShspawn("} {
		i := strings.Index(text, fn)
		if i < 0 {
			t.Fatalf("%s missing", fn)
		}
		body := text[i:]
		if end := strings.Index(body[1:], "\nfunc "); end > 0 {
			body = body[:end+1]
		}
		// The handler must hand spawnProcess whatever the operator gave it and
		// let the shared ladder decide, so it must not build a fallback itself.
		if !strings.Contains(body, "spawnProcess(targetExe, shellcode,") {
			t.Fatalf("%s no longer delegates to spawnProcess", fn)
		}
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

// TestArgueMessagesCoverBothPlatforms exercises the message builders directly, so
// the Linux/darwin branch (argueSupported == false) is verified on every host
// instead of only on a runner whose GOOS makes it true. The bug class: an agent
// reporting "argue set" while no PEB rewrite exists for that platform.
func TestArgueMessagesCoverBothPlatforms(t *testing.T) {
	if got, want := argueSetMessage("cmd.exe /c echo hi", true), "argue set to: cmd.exe /c echo hi"; got != want {
		t.Fatalf("supported set = %q, want %q", got, want)
	}
	if got := argueSetMessage("cmd.exe /c echo hi", false); !strings.Contains(got, "NOT applied") {
		t.Fatalf("unsupported set claimed success: %q", got)
	}
	if got, want := argueReadMessage("", true), "argue: unset (children expose their real command line)"; got != want {
		t.Fatalf("supported unset read = %q, want %q", got, want)
	}
	if got, want := argueReadMessage("cmd.exe /c echo hi", true), "argue: cmd.exe /c echo hi"; got != want {
		t.Fatalf("supported read = %q, want %q", got, want)
	}
	if got := argueReadMessage("cmd.exe /c echo hi", false); !strings.Contains(got, "cmd.exe /c echo hi") || !strings.Contains(got, "Windows-only") {
		t.Fatalf("unsupported read hid the value or the caveat: %q", got)
	}
}

func TestArgueRoundTrip(t *testing.T) {
	resetSpawnState(t)

	if got := currentArgue(); got != "" {
		t.Fatalf("unset argue = %q", got)
	}

	var res TaskResult
	handleSetArgue(Task{Command: "cmd.exe /c echo hi"}, &res)
	// Windows can apply the disguise; the other two agents must say they cannot
	// rather than reporting a success that never happens.
	if argueSupported {
		if res.Output != "argue set to: cmd.exe /c echo hi" {
			t.Fatalf("set output = %q", res.Output)
		}
	} else if !strings.Contains(res.Output, "NOT applied") {
		t.Fatalf("unsupported platform claimed success: %q", res.Output)
	}
	if got := currentArgue(); got != "cmd.exe /c echo hi" {
		t.Fatalf("stored argue = %q", got)
	}

	// Empty is a read.
	res = TaskResult{}
	handleSetArgue(Task{}, &res)
	if !strings.Contains(res.Output, "argue: cmd.exe /c echo hi") {
		t.Fatalf("read output = %q", res.Output)
	}
	if argueSupported && res.Output != "argue: cmd.exe /c echo hi" {
		t.Fatalf("supported platform must not add a caveat: %q", res.Output)
	}
	if !argueSupported && !strings.Contains(res.Output, "Windows-only") {
		t.Fatalf("unsupported platform hid the caveat: %q", res.Output)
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
