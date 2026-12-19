//go:build windows
// +build windows

package main

// Windows implementation of the Defender exclusion tasks. The MpPreference
// cmdlets exist on Windows 10/11 (and Server 2016+ with the Defender module).
// Every call passes a fixed, literal script through argv; an operator value
// travels in an environment variable the script reads as a plain string, so
// PowerShell never parses it as code. Failures from Tamper Protection, policy
// or a missing cmdlet are returned verbatim instead of being reported as
// success.

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	defenderExcludeTimeout = 30 * time.Second
	defenderExcludeEnvVar  = "ZSHELL_DEFENDER_EXCLUDE"
)

// runDefenderPowerShell runs a fixed script with bounded timeout. value, when
// non-empty, is handed to the script as the ZSHELL_DEFENDER_EXCLUDE
// environment variable (never concatenated into the command line). Trimmed
// stdout is returned; on failure the real stderr is included.
func runDefenderPowerShell(script, value string) (string, error) {
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	if value != "" {
		cmd.Env = append(os.Environ(), defenderExcludeEnvVar+"="+value)
	}
	applyHideWindow(cmd)
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("powershell.exe not available: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		stdout := strings.TrimSpace(out.String())
		stderr := strings.TrimSpace(errOut.String())
		if err != nil {
			if stderr != "" {
				return "", fmt.Errorf("%v: %s", err, stderr)
			}
			return "", fmt.Errorf("%v", err)
		}
		return stdout, nil
	case <-time.After(defenderExcludeTimeout):
		_ = cmd.Process.Kill()
		return "", fmt.Errorf("Get-MpPreference/Add-MpPreference timed out after %s", defenderExcludeTimeout)
	}
}

// defenderExcludeList returns the exclusion lists and the preference source as
// compact JSON, read-only.
func defenderExcludeList() (string, error) {
	script := `$ErrorActionPreference='Stop'; ` +
		`$p = Get-MpPreference; ` +
		`$o = [ordered]@{ Exclusions = [ordered]@{ Path = @($p.ExclusionPath); Process = @($p.ExclusionProcess); Extension = @($p.ExclusionExtension) }; ` +
		`TamperProtected = $null; ` +
		`LastUpdated = [string]$p.AntivirusSignatureLastUpdated }; ` +
		`try { $s = Get-MpComputerStatus -ErrorAction Stop; $o.TamperProtected = [bool]$s.TamperProtectionSource } catch { }; ` +
		`$o | ConvertTo-Json -Depth 4 -Compress`
	out, err := runDefenderPowerShell(script, "")
	if err != nil {
		return "", fmt.Errorf("defender_exclude_list: %v", err)
	}
	if out == "" {
		return "", fmt.Errorf("defender_exclude_list: Get-MpPreference returned no data")
	}
	return out, nil
}

// defenderExcludeChange adds or removes one exclusion. kind is "path" or
// "process" and value has already been validated by the caller.
func defenderExcludeChange(action, kind, value string) (string, error) {
	verb := "Add"
	if action == "remove" {
		verb = "Remove"
	}
	param := "ExclusionPath"
	if kind == "process" {
		param = "ExclusionProcess"
	}
	script := fmt.Sprintf(`$ErrorActionPreference='Stop'; $v = [string]$env:ZSHELL_DEFENDER_EXCLUDE; `+
		`if ([string]::IsNullOrEmpty($v)) { Write-Error 'empty exclusion value'; exit 1 }; `+
		`try { %s-MpPreference -%s $v -ErrorAction Stop } catch { Write-Error $_; exit 1 }; `+
		`Write-Output ("ok: %s-MpPreference -%s " + $v)`, verb, param, verb, param)
	out, err := runDefenderPowerShell(script, value)
	if err != nil {
		return "", fmt.Errorf("defender_exclude_%s (%s): %v", action, kind, err)
	}
	if strings.TrimSpace(out) == "" {
		out = fmt.Sprintf("ok: %s-MpPreference -%s %s", verb, param, value)
	}
	return out, nil
}
