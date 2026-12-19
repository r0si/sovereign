//go:build linux || darwin
// +build linux darwin

package main

// Non-Windows implementation of the system administration tasks. Windows-only
// capabilities answer with an explicit "is Windows-only" error rather than
// pretending to succeed; the cross-platform ones use the platform's own tools
// via argv (never a shell).

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

const sysadminCmdTimeout = 20 * time.Second

// runSysadminCommand runs name with args under a bounded timeout and returns
// combined output. Missing binaries are reported explicitly.
func runSysadminCommand(name string, args ...string) (string, error) {
	if _, err := exec.LookPath(name); err != nil {
		return "", fmt.Errorf("%s not found", name)
	}
	ctx, cancel := context.WithTimeout(context.Background(), sysadminCmdTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	trimmed := strings.TrimSpace(string(out))
	if err != nil {
		if trimmed != "" {
			return "", fmt.Errorf("%s %s: %v: %s", name, strings.Join(args, " "), err, trimmed)
		}
		return "", fmt.Errorf("%s %s: %v", name, strings.Join(args, " "), err)
	}
	return trimmed, nil
}

// sysadminServiceManage maps the validated action onto systemctl on Linux
// (systemd is the assumed init). On macOS, launchctl handles start/stop but
// not the full action set, so only that subset is offered.
func sysadminServiceManage(goos, action, service, startType, binaryPath string) (string, error) {
	unit := service
	if goos == "linux" {
		if !strings.Contains(unit, ".") {
			unit += ".service"
		}
		// systemctl verbs. config/delete are not supported here: changing a
		// unit file or deleting it is file management, not a service action.
		switch action {
		case "start":
			out, err := runSysadminCommand("systemctl", "start", unit)
			if err != nil {
				return "", fmt.Errorf("service_manage: %v", err)
			}
			return fmt.Sprintf("service %s started: %s", unit, out), nil
		case "stop":
			if _, err := runSysadminCommand("systemctl", "stop", unit); err != nil {
				return "", fmt.Errorf("service_manage: %v", err)
			}
			return fmt.Sprintf("service %s stopped", unit), nil
		case "restart":
			if _, err := runSysadminCommand("systemctl", "restart", unit); err != nil {
				return "", fmt.Errorf("service_manage: %v", err)
			}
			return fmt.Sprintf("service %s restarted", unit), nil
		case "pause":
			if _, err := runSysadminCommand("systemctl", "pause", unit); err != nil {
				return "", fmt.Errorf("service_manage: pause is not supported on Linux: %v", err)
			}
			return fmt.Sprintf("service %s paused", unit), nil
		case "resume":
			if _, err := runSysadminCommand("systemctl", "resume", unit); err != nil {
				return "", fmt.Errorf("service_manage: resume is not supported on Linux: %v", err)
			}
			return fmt.Sprintf("service %s resumed", unit), nil
		case "config":
			if binaryPath != "" {
				return "", fmt.Errorf("service_manage: changing a Linux unit's binary path is not supported; edit the unit file via the file tasks")
			}
			var enable string
			switch startType {
			case "auto", "delayed":
				enable = "enable"
			case "disabled":
				enable = "disable"
			case "demand":
				return "", fmt.Errorf("service_manage: start type 'demand' is not supported with systemctl enable/disable")
			default:
				return "", fmt.Errorf("service_manage: invalid start type %q", startType)
			}
			if _, err := runSysadminCommand("systemctl", enable, unit); err != nil {
				return "", fmt.Errorf("service_manage: %v", err)
			}
			return fmt.Sprintf("service %s %sd", unit, map[string]string{"enable": "enabl", "disable": "disabl"}[enable]), nil
		case "delete":
			return "", fmt.Errorf("service_manage: deleting a systemd unit is not supported; remove the unit file via the file tasks")
		}
		return "", fmt.Errorf("service_manage: unsupported action %q", action)
	}
	// darwin
	label := strings.TrimSuffix(service, ".plist")
	switch action {
	case "start":
		if _, err := runSysadminCommand("launchctl", "kickstart", "system/"+label); err != nil {
			return "", fmt.Errorf("service_manage: %v", err)
		}
		return fmt.Sprintf("service %s started", label), nil
	case "stop":
		if _, err := runSysadminCommand("launchctl", "bootout", "system/"+label); err != nil {
			return "", fmt.Errorf("service_manage: %v", err)
		}
		return fmt.Sprintf("service %s stopped", label), nil
	case "restart":
		if _, err := runSysadminCommand("launchctl", "kickstart", "-k", "system/"+label); err != nil {
			return "", fmt.Errorf("service_manage: %v", err)
		}
		return fmt.Sprintf("service %s restarted", label), nil
	}
	return "", fmt.Errorf("service_manage: action %q is not supported on macOS (supported: start, stop, restart)", action)
}

func sysadminProxySet(server, override string) (string, error) {
	return "", fmt.Errorf("proxy_set is Windows-only")
}

func sysadminProxyClear() (string, error) {
	return "", fmt.Errorf("proxy_clear is Windows-only")
}

func sysadminRegList(rootTag, path string, depth, maxEntries int, values bool) (string, error) {
	return "", fmt.Errorf("reg_list is Windows-only")
}

func sysadminLogoff() (string, error) {
	return "", fmt.Errorf("logoff is Windows-only")
}

// sysadminLockScreen locks the interactive session with the desktop's own
// session manager, reporting explicitly when none is available.
func sysadminLockScreen(goos string) (string, error) {
	if goos == "darwin" {
		out, err := runSysadminCommand("/System/Library/CoreServices/Menu Extras/User.menu/Contents/Resources/CGSession", "-suspend")
		if err != nil {
			return "", fmt.Errorf("lock_screen: %v", err)
		}
		return "desktop lock requested: " + out, nil
	}
	// Linux: prefer loginctl, fall back to xdg-screensaver.
	var lastErr error
	for _, attempt := range []struct {
		bin  string
		args []string
	}{
		{"loginctl", []string{"lock-session"}},
		{"xdg-screensaver", []string{"lock"}},
	} {
		out, err := runSysadminCommand(attempt.bin, attempt.args...)
		if err == nil {
			return "desktop locked: " + out, nil
		}
		lastErr = err
	}
	return "", fmt.Errorf("lock_screen: no working session lock tool (%v)", lastErr)
}

// sysadminSuspend suspends or hibernates via systemd/logind on Linux and
// pmset on macOS.
func sysadminSuspend(goos string, hibernate bool) (string, error) {
	if goos == "darwin" {
		if hibernate {
			return "", fmt.Errorf("hibernate is not supported on macOS")
		}
		if _, err := runSysadminCommand("pmset", "sleepnow"); err != nil {
			return "", fmt.Errorf("sleep: %v", err)
		}
		return "sleep requested", nil
	}
	verb, label := "suspend", "sleep"
	if hibernate {
		verb, label = "hibernate", "hibernate"
	}
	if _, err := runSysadminCommand("systemctl", verb); err != nil {
		return "", fmt.Errorf("%s: %v", label, err)
	}
	return label + " requested", nil
}

// ensure runtime import is used on both build targets.
var _ = runtime.GOOS
