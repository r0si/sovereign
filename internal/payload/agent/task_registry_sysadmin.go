//go:build linux || windows || darwin
// +build linux windows darwin

package main

// Task registry: the optional "sysadmin" module (see internal/payload/agent_modules.go).
// The generator drops this file whole when the operator excludes the module;
// every entry point below disappears with it and the linker dead-codes the
// unreferenced handlers.

func init() {
	taskHandlers["service_manage"] = handleServiceManage
	taskHandlers["proxy_set"] = handleProxySet
	taskHandlers["proxy_clear"] = handleProxyClear
	taskHandlers["hosts_get"] = handleHostsGet
	taskHandlers["hosts_add"] = handleHostsAdd
	taskHandlers["hosts_remove"] = handleHostsRemove
	taskHandlers["reg_list"] = handleRegList
	taskHandlers["lock_screen"] = handleLockScreen
	taskHandlers["logoff"] = handleLogoff
	taskHandlers["sleep"] = handleSleep
	taskHandlers["hibernate"] = handleHibernate
}
