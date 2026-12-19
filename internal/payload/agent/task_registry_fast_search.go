//go:build linux || windows || darwin
// +build linux windows darwin

package main

// Task registry: the optional "fast_search" module (see internal/payload/agent_modules.go).
// The generator drops this file whole when the operator excludes the module;
// the task then answers with the honest "module excluded at generation time"
// message instead of linking the USN reader into a slim payload.

func init() {
	taskHandlers["file_fast_search"] = handleFileFastSearch
}
