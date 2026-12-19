//go:build linux || windows || darwin
// +build linux windows darwin

package main

// Task registry: the optional "runtime_modules" module (see
// internal/payload/agent_modules.go). The generator drops this file whole
// when the operator excludes the module; exec_module then answers with the
// honest "module excluded at generation time" message instead of linking the
// reflective loader into a slim payload.
func init() {
	taskHandlers["exec_module"] = handleExecModule
}
