package main

// Pure-logic tests for screen_record_* (optional "screen" module). No ffmpeg
// runs here: the argument builders and option parsers are pinned directly.

import (
	"strings"
	"testing"
)

func TestParseScreenRecordDisplay(t *testing.T) {
	for in, want := range map[string]int{"": 0, "display=0": 0, "display=2": 2, "DISPLAY=8": 8, " display=1 , display=3 ": 3} {
		got, err := parseScreenRecordDisplay(in)
		if err != nil || got != want {
			t.Errorf("parseScreenRecordDisplay(%q) = %d,%v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"display=9", "display=-1", "display=abc", "monitor=1", "display=1|evil"} {
		if _, err := parseScreenRecordDisplay(bad); err == nil {
			t.Errorf("parseScreenRecordDisplay(%q) must fail", bad)
		}
	}
}

func TestParseScreenRecordOptions(t *testing.T) {
	opts, err := parseScreenRecordOptions("")
	if err != nil || opts.FPS != 15 || opts.MaxSeconds != 600 || opts.Format != "mp4" {
		t.Fatalf("defaults = %+v err=%v", opts, err)
	}
	opts, err = parseScreenRecordOptions("fps=30, max_seconds=3600, fmt=mp4")
	if err != nil || opts.FPS != 30 || opts.MaxSeconds != 3600 {
		t.Fatalf("parsed = %+v err=%v", opts, err)
	}
	for _, bad := range []string{"fps=0", "fps=31", "max_seconds=0", "max_seconds=3601", "fmt=avi", "codec=x", "fps"} {
		if _, err := parseScreenRecordOptions(bad); err == nil {
			t.Errorf("parseScreenRecordOptions(%q) must fail", bad)
		}
	}
}

func TestBuildScreenRecordFFmpegArgsWindows(t *testing.T) {
	rect := screenRect{X: -1920, Y: 0, Width: 1920, Height: 1080}
	args, err := buildScreenRecordFFmpegArgs("windows", rect, true, 2, 15, 30, "", `C:\Temp\rec.mp4`)
	if err != nil {
		t.Fatalf("windows args: %v", err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"-f gdigrab", "-framerate 15", "-offset_x -1920", "-offset_y 0", "-video_size 1920x1080", "-i desktop", "-t 30", "-c:v libx264", `-y C:\Temp\rec.mp4`} {
		if !strings.Contains(joined, want) {
			t.Errorf("windows args missing %q: %s", want, joined)
		}
	}
	// display 0 captures the whole virtual desktop: no offset/size override.
	all, err := buildScreenRecordFFmpegArgs("windows", rect, true, 0, 15, 30, "", `C:\Temp\rec.mp4`)
	if err != nil {
		t.Fatalf("windows all-desktop args: %v", err)
	}
	if strings.Contains(strings.Join(all, " "), "-offset_x") {
		t.Errorf("display=0 must not carry a monitor offset: %v", all)
	}
}

func TestBuildScreenRecordFFmpegArgsLinuxAndDarwin(t *testing.T) {
	rect := screenRect{Width: 2560, Height: 1440}
	args, err := buildScreenRecordFFmpegArgs("linux", rect, true, 0, 10, 60, ":1.0", "/tmp/rec.mp4")
	if err != nil || !strings.Contains(strings.Join(args, " "), "-f x11grab") || !strings.Contains(strings.Join(args, " "), "-i :1.0+0,0") {
		t.Fatalf("linux args = %v err=%v", args, err)
	}
	if _, err := buildScreenRecordFFmpegArgs("linux", screenRect{}, false, 0, 10, 60, "", "/tmp/rec.mp4"); err == nil {
		t.Error("linux without a display geometry must fail")
	}
	if _, err := buildScreenRecordFFmpegArgs("darwin", rect, true, 1, 10, 60, "", "/tmp/rec.mp4"); err == nil {
		t.Error("darwin monitor selection must fail")
	}
	dar, err := buildScreenRecordFFmpegArgs("darwin", rect, true, 0, 10, 60, "", "/tmp/rec.mp4")
	if err != nil || !strings.Contains(strings.Join(dar, " "), "-f avfoundation") {
		t.Errorf("darwin args = %v err=%v", dar, err)
	}
	for _, bad := range []struct {
		goos, out string
		fps, max  int
	}{
		{"plan9", "/tmp/r.mp4", 10, 60},
		{"windows", `C:\r.mp4`, 0, 60},
		{"windows", `C:\r.mp4`, 10, 0},
		{"windows", "", 10, 60},
	} {
		if _, err := buildScreenRecordFFmpegArgs(bad.goos, rect, true, 0, bad.fps, bad.max, "", bad.out); err == nil {
			t.Errorf("bad args %+v must fail", bad)
		}
	}
}

func TestScreenRecordLogIsBounded(t *testing.T) {
	l := &screenRecordLog{limit: 16}
	n, _ := l.Write([]byte(strings.Repeat("a", 100)))
	if n != 100 {
		t.Fatalf("Write must report the full length, got %d", n)
	}
	if got := l.String(); len(got) != 16 {
		t.Fatalf("log len = %d, want 16", len(got))
	}
}
