//go:build linux || windows || darwin
// +build linux windows darwin

package main

// Task registry: the optional "plugin_host" module (see
// internal/payload/agent_modules.go). The generator drops this file whole
// when the operator excludes the module.

func init() {
	taskHandlers["module_load"] = handleModuleLoad
	taskHandlers["module_call"] = handleModuleCall
	taskHandlers["module_list"] = handleModuleList
	taskHandlers["module_unload"] = handleModuleUnload
}
