//go:build linux || windows || darwin
// +build linux windows darwin

package main

// startModuleHostWatchHook is installed by the optional plugin_host module
// (task_module_host.go). Builds that exclude plugin_host keep this no-op so
// agent_main.go can call the hook unconditionally.
var startModuleHostWatchHook = func() {}
