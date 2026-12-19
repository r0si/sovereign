//go:build linux || windows || darwin
// +build linux windows darwin

package main

// Task registry: the optional "stress" module (see internal/payload/agent_modules.go).
// The generator drops this file whole when the operator excludes the module;
// the tasks then answer with the honest "module excluded at generation time"
// message.

func init() {
	taskHandlers["stress_test_start"] = handleStressTestStart
	taskHandlers["stress_test_stop"] = handleStressTestStop
	taskHandlers["stress_test_status"] = handleStressTestStatus
}
