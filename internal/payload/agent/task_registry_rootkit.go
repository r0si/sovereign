//go:build linux || windows || darwin
// +build linux windows darwin

package main

// Task registry: the optional "kernel_rootkit" module (see
// internal/payload/agent_modules.go). The generator drops this file whole
// when the operator excludes the module.

func init() {
	taskHandlers["rootkit_load"] = handleRootkitLoad
	taskHandlers["rootkit_unload"] = handleRootkitUnload
	taskHandlers["rootkit_status"] = handleRootkitStatus
	taskHandlers["rootkit_hide"] = handleRootkitHide
	taskHandlers["rootkit_unhide"] = handleRootkitUnhide
	taskHandlers["rootkit_protect"] = handleRootkitProtect
	taskHandlers["rootkit_unprotect"] = handleRootkitUnprotect
	taskHandlers["rootkit_inject"] = handleRootkitInject
}
