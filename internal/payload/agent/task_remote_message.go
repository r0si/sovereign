//go:build linux || windows || darwin
// +build linux windows darwin

package main

// Standalone one-way operator notice (core task, not the webrtc module).
// The WebRTC signalling session can still push the same dialog through its
// in-session message frame; this handler makes the capability available to a
// plain agent with no live session, using the same sanitiser and the same
// per-OS showRemoteMessage implementation.

import "fmt"

// handleRemoteMessage validates and displays an operator message dialog.
// The text is DISPLAYED, never executed: sanitisers strip NULs/control
// characters and bound the size before it reaches MessageBoxW/dialog tools.
func handleRemoteMessage(task Task, res *TaskResult) {
	text, err := sanitizeRemoteMessage(task.Command)
	if err != nil {
		res.Error = "remote_message: " + err.Error()
		return
	}
	title := sanitizeRemoteMessageTitle(task.Data)
	if err := showRemoteMessage(title, text); err != nil {
		res.Error = "remote_message: " + err.Error()
		return
	}
	res.Output = fmt.Sprintf("message shown (%d bytes)", len(text))
}
