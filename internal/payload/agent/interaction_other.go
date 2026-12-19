//go:build linux || darwin
// +build linux darwin

package main

// Non-Windows side of the "interaction" module. The chat window needs the
// Win32 child-control API, so opening a session answers with an explicit
// "Windows-only" error instead of pretending a window exists. Send and close
// then simply find no open session.

import "fmt"

func runChatSession(s *chatSession) {
	chatCloseReady(s, fmt.Errorf("remote_chat_open is Windows-only"))
	chatSessionRemove(s)
	s.finish()
}

func chatRefreshWindow(_ *chatSession) {}

func chatCloseWindow(_ *chatSession) {}
