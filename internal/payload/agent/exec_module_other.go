//go:build !windows
// +build !windows

package main

import (
	"encoding/base64"
	"strings"
)

// exec_module maps a PE image in the agent's own process. That contract exists
// only on Windows (the Windows implementation lives in exec_module_windows.go);
// on other platforms the task answers with a named, honest error so an operator
// never mistakes "queued" for "supported".
//
// Note: the request is still validated statically (PE header, machine type and
// export presence) so a mislabelled or malformed module is reported precisely
// rather than as a bare "unsupported" message.
func handleExecModule(task Task, res *TaskResult) {
	raw := strings.TrimSpace(task.Data)
	if raw != "" {
		if img, err := base64.StdEncoding.DecodeString(raw); err == nil && len(img) > 0 {
			export := "Run"
			if parts := strings.SplitN(task.Command, "|", 2); len(parts) > 0 && strings.TrimSpace(parts[0]) != "" {
				export = strings.TrimSpace(parts[0])
			}
			hostArch, hostIs64 := hostModuleArch()
			if verr := validateModuleImageForHost(img, export, hostArch, hostIs64); verr != nil {
				res.Error = verr.Error() + " (PE modules are only executable on Windows agents)"
				return
			}
		}
	}
	res.Error = "exec_module is only supported on Windows agents (PE reflective loader unavailable on this platform)"
}
