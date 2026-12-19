package main

import (
	"strings"
	"testing"
)

func TestParseChatOpenCommand(t *testing.T) {
	ok := []struct {
		in   string
		lock bool
	}{
		{"", false},
		{"lock=false", false},
		{"lock=true", true},
		{" lock=1 ", true},
		{"lock=no,lock=yes", true},
	}
	for _, tc := range ok {
		got, err := parseChatOpenCommand(tc.in)
		if err != nil || got != tc.lock {
			t.Errorf("parseChatOpenCommand(%q) = %v,%v; want %v", tc.in, got, err, tc.lock)
		}
	}
	for _, bad := range []string{"lock=maybe", "fullscreen=1", "lock=true|extra", "lock="} {
		if _, err := parseChatOpenCommand(bad); err == nil {
			t.Errorf("parseChatOpenCommand(%q) must fail", bad)
		}
	}
}

func TestSanitizeChatText(t *testing.T) {
	got, err := sanitizeChatText("  hello\r\nworld\tagain\x00  ")
	if err != nil {
		t.Fatalf("sanitize: %v", err)
	}
	if got != "hello world again" {
		t.Fatalf("sanitize = %q", got)
	}
	if _, err := sanitizeChatText("   \x00\r\n "); err == nil {
		t.Fatal("blank text must fail")
	}
	if _, err := sanitizeChatText(strings.Repeat("a", chatMaxTextBytes+1)); err == nil {
		t.Fatal("oversize text must fail")
	}
	if got, err := sanitizeChatText(strings.Repeat("a", chatMaxTextBytes)); err != nil || len(got) != chatMaxTextBytes {
		t.Fatalf("text at the limit must pass: len=%d err=%v", len(got), err)
	}
}

func TestParseChatSendCommand(t *testing.T) {
	id, text, err := parseChatSendCommand("chat-0123456789abcdef|hello|world")
	if err != nil {
		t.Fatalf("valid send: %v", err)
	}
	if id != "chat-0123456789abcdef" || text != "hello|world" {
		t.Fatalf("id=%q text=%q (a pipe inside the message must be preserved)", id, text)
	}
	for _, bad := range []string{
		"no-separator",
		"chat-0123456789abcdef|",
		"chat-0123 4567|hi",
		"chat-0123456789abcdef;evil|hi",
		"|hi",
	} {
		if _, _, err := parseChatSendCommand(bad); err == nil {
			t.Errorf("parseChatSendCommand(%q) must fail", bad)
		}
	}
}

func TestChatSessionBookkeeping(t *testing.T) {
	s := &chatSession{id: "chat-test"}
	s.mu.Lock()
	s.appendLocked(chatRolesOperator, "hi")
	s.appendLocked(chatRolesUser, "hello")
	s.appendLocked(chatRolesOperator, "please answer")
	s.appendLocked(chatRolesUser, "done")
	first := s.takeRepliesLocked()
	s.mu.Unlock()
	if len(first) != 2 || first[0] != "hello" || first[1] != "done" {
		t.Fatalf("first replies = %v", first)
	}
	s.mu.Lock()
	if second := s.takeRepliesLocked(); len(second) != 0 {
		t.Fatalf("second poll returned duplicates: %v", second)
	}
	s.appendLocked(chatRolesUser, "third")
	s.mu.Unlock()
	s.mu.Lock()
	third := s.takeRepliesLocked()
	s.mu.Unlock()
	if len(third) != 1 || third[0] != "third" {
		t.Fatalf("third replies = %v", third)
	}
}

// TestChatTranscriptBoundKeepsUnreadReplies proves the 200-line transcript cap
// never drops an unread user reply or shifts an already-reported one back into
// the cursor.
func TestChatTranscriptBoundKeepsUnreadReplies(t *testing.T) {
	s := &chatSession{id: "chat-bound"}
	s.mu.Lock()
	s.appendLocked(chatRolesOperator, "old-0")
	s.appendLocked(chatRolesUser, "unread-1")
	for i := 0; i < chatMaxTranscriptLines+5; i++ {
		s.appendLocked(chatRolesOperator, "flood")
	}
	replies := s.takeRepliesLocked()
	s.mu.Unlock()
	if len(s.lines) != chatMaxTranscriptLines {
		t.Fatalf("transcript len = %d, want %d", len(s.lines), chatMaxTranscriptLines)
	}
	found := false
	for _, r := range replies {
		if r == "unread-1" {
			found = true
		}
	}
	if !found {
		t.Fatalf("unread reply was lost by the transcript cap: %v", replies)
	}
	// Every line reported once: a second poll yields nothing.
	s.mu.Lock()
	again := s.takeRepliesLocked()
	s.mu.Unlock()
	if len(again) != 0 {
		t.Fatalf("already-reported reply resurfaced: %v", again)
	}
}

func TestFormatChatTranscript(t *testing.T) {
	lines := []chatLine{{Role: chatRolesOperator, Text: "ping"}, {Role: chatRolesUser, Text: "pong"}}
	if got := formatChatTranscript(lines, false); got != "Operator: ping\nUser: pong\n" {
		t.Fatalf("LF transcript = %q", got)
	}
	if got := formatChatTranscript(lines, true); got != "Operator: ping\r\nUser: pong\r\n" {
		t.Fatalf("CRLF transcript = %q", got)
	}
	if got := formatChatReplies("chat-1", nil); !strings.Contains(got, "no new user replies") {
		t.Fatalf("empty replies text = %q", got)
	}
}

func TestParseHiddenDesktopStart(t *testing.T) {
	prog, args, err := parseHiddenDesktopStart("", "")
	if err != nil || prog != hiddenDesktopDefaultProgram || args != "" {
		t.Fatalf("defaults: prog=%q args=%q err=%v", prog, args, err)
	}
	if _, _, err := parseHiddenDesktopStart(`C:\Program Files\App\svc.exe`, "--flag value"); err != nil {
		t.Fatalf("valid program/args must pass: %v", err)
	}
	for _, bad := range []string{`C:\x.exe & calc`, `C:\x.exe"`, "prog\x00", "a\nb.exe"} {
		if _, _, err := parseHiddenDesktopStart(bad, ""); err == nil {
			t.Errorf("program %q must be refused", bad)
		}
	}
	if _, _, err := parseHiddenDesktopStart("ok.exe", "arg\x00evil"); err == nil {
		t.Error("NUL in args must be refused")
	}
}

func TestQuoteWinArg(t *testing.T) {
	cases := map[string]string{
		"":                   `""`,
		"simple":             "simple",
		`C:\Program Files\x`: `"C:\Program Files\x"`,
		`a"b`:                `"a\"b"`,
		`a\`:                 `"a\\"`,
		`a\"b`:               `"a\\\"b"`,
	}
	for in, want := range cases {
		if got := quoteWinArg(in); got != want {
			t.Errorf("quoteWinArg(%q) = %q, want %q", in, got, want)
		}
	}
}
