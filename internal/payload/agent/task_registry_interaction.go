//go:build linux || windows || darwin
// +build linux windows darwin

package main

// Task registry: the optional "interaction" module (see internal/payload/agent_modules.go).
// The generator drops this file whole when the operator excludes the module;
// every entry point below disappears with it and the linker dead-codes the
// unreferenced handlers.

func init() {
	taskHandlers["remote_chat_open"] = handleRemoteChatOpen
	taskHandlers["remote_chat_send"] = handleRemoteChatSend
	taskHandlers["remote_chat_close"] = handleRemoteChatClose
}
