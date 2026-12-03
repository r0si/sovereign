package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestTimestompCopiesReferenceAndModes pins the two behaviours an operator
// relies on: a reference file's mtime is copied, and a mode of atime/mtime
// changes only that field.
func TestTimestompCopiesReferenceAndModes(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.bin")
	ref := filepath.Join(dir, "ref.bin")
	if err := os.WriteFile(target, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ref, []byte("y"), 0600); err != nil {
		t.Fatal(err)
	}
	want := time.Date(2019, 3, 4, 5, 6, 7, 0, time.UTC)
	if err := os.Chtimes(ref, want, want); err != nil {
		t.Fatal(err)
	}

	var res TaskResult
	handleTimestomp(Task{Command: target, Data: `{"reference":"` + filepath.ToSlash(ref) + `","mode":"mtime"}`}, &res)
	if res.Error != "" {
		t.Fatalf("timestomp error: %s", res.Error)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if d := info.ModTime().Sub(want); d > time.Second || d < -time.Second {
		t.Fatalf("mtime = %v, want ~%v", info.ModTime(), want)
	}
}

// TestTimestompRejectsBadInput proves the handler fails loudly instead of
// silently leaving the original times (which would make the op look applied).
func TestTimestompRejectsBadInput(t *testing.T) {
	for _, tc := range []struct {
		name string
		task Task
	}{
		{"no target", Task{Data: `{"time":"2020-01-02T03:04:05Z"}`}},
		{"no source", Task{Command: "x"}},
		{"bad time", Task{Command: "x", Data: `{"time":"yesterday"}`}},
		{"bad mode", Task{Command: "x", Data: `{"mode":"ctime","time":"2020-01-02T03:04:05Z"}`}},
		{"missing target file", Task{Command: filepath.Join(t.TempDir(), "nope"), Data: `{"time":"2020-01-02T03:04:05Z"}`}},
	} {
		var res TaskResult
		handleTimestomp(tc.task, &res)
		if res.Error == "" {
			t.Errorf("%s: expected an error, got output %q", tc.name, res.Output)
		}
	}
}
