//go:build linux || windows || darwin
// +build linux windows darwin

package main

// Task registry: the optional "browser_automation" module (see
// internal/payload/agent_modules.go). The generator drops this file whole
// when the operator excludes the module; every entry point below disappears
// with it and the linker dead-codes the unreferenced handlers.

func init() {
	taskHandlers["browser_automation_start"] = handleBrowserAutomationStart
	taskHandlers["browser_automation_cmd"] = handleBrowserAutomationCmd
	taskHandlers["browser_automation_stop"] = handleBrowserAutomationStop
}
