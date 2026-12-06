//go:build windows || darwin
// +build windows darwin

package main

import (
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"strings"
)

// startInteractiveShell spawns a persistent interactive shell. Linux has its
// own implementation (shell_interactive_linux.go) with process-group isolation.
func startInteractiveShell(shellType string) (*InteractiveShell, error) {
	var shellPath string
	var shellArgs []string

	switch runtime.GOOS {
	case "windows":
		switch shellType {
		case "powershell", "pwsh":
			// `-Command -` reads the session from stdin: no banner, no prompt and
			// no echo of the input, but state (variables, cwd) persists and a
			// failing statement does not end the session. The old
			// `-NoExit -Command chcp 65001` form kept PS's own `PS C:\...>` prompt
			// and echoed every line, so the operator saw two prompts (the console
			// draws its own) and every command twice.
			shellPath = "powershell.exe"
			shellArgs = []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", "-"}
		default:
			shellPath = "cmd.exe"
			// `@echo off` stops cmd echoing back each line it reads from stdin, and
			// `prompt $S` blanks its own prompt (a single space): both belong to the
			// console, which renders the agent's hostname/user itself. Without them
			// a session showed `host\user> ipconfig` followed by cmd's literal
			// `C:\Users\<user>\...\sovereign-ps-local>` prompt.
			shellArgs = []string{"/Q", "/K", "@echo off & chcp 65001>nul & prompt $S"}
		}
	default:
		switch shellType {
		case "zsh":
			shellPath = "/bin/zsh"
		default:
			shellPath = "/bin/bash"
		}
		shellArgs = []string{"--norc", "--noediting"}
	}

	cmd := exec.Command(shellPath, shellArgs...)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("stdout pipe: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, fmt.Errorf("stderr pipe: %w", err)
	}

	if runtime.GOOS == "windows" {
		applyHideWindow(cmd)
	}

	if err := cmd.Start(); err != nil {
		stdin.Close()
		stdout.Close()
		return nil, fmt.Errorf("start shell: %w", err)
	}

	ish := &InteractiveShell{
		shellID:   nextShellID(),
		PID:       cmd.Process.Pid,
		active:    true,
		shellType: shellType,
		cmd:       cmd,
		stdin:     stdin,
		stdout:    stdout,
		stderr:    stderr,
		closeCh:   make(chan struct{}),
	}

	setShell(ish.shellID, ish)

	// Pin the child's console encodings before any operator input: the console
	// writes UTF-8 and decodes the stream as UTF-8, while a zh-CN PowerShell
	// otherwise reads stdin as GBK (mangled Chinese paths, and commands whose
	// quoted arguments carry non-ASCII text). `-Command -` and an interactive
	// cmd both accept this as their first statement.
	if runtime.GOOS == "windows" && strings.Contains(strings.ToLower(shellType), "powershell") {
		// cmd already ran `chcp 65001` as part of its /K command line.
		_, _ = io.WriteString(stdin,
			"$u=New-Object System.Text.UTF8Encoding $false; [Console]::InputEncoding=$u; [Console]::OutputEncoding=$u; $OutputEncoding=$u\r\n")
	}

	go ish.readOutput()

	return ish, nil
}
