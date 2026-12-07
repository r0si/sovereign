//go:build linux || windows || darwin
// +build linux windows darwin

package main

import "strings"

// `set_spawnto` and `set_argue` mirror Cobalt Strike's spawnto/argue: they change
// the session defaults that spawn-and-inject techniques read, not a per-task
// argument. Per-task targets still win over the session default.
func handleSetSpawnTo(task Task, res *TaskResult) {
	image := strings.TrimSpace(task.Command)
	if image == "" {
		spawnMu.RLock()
		cur := spawnToImage
		spawnMu.RUnlock()
		if cur == "" {
			res.Output = "spawnto: unset (spawn falls back to a random benign host)"
		} else {
			res.Output = "spawnto: " + cur
		}
		return
	}
	if strings.EqualFold(image, "clear") || strings.EqualFold(image, "reset") || image == "-" {
		setSpawnTo("")
		res.Output = "spawnto cleared (random benign host per call)"
		return
	}
	setSpawnTo(image)
	res.Output = "spawnto set to " + image
}

// argueSetMessage is the operator-facing result of setting argue. It is a pure
// function so both platform branches are testable on any host: the supported
// branch (Windows applies the PEB rewrite) and the unsupported one (Linux/darwin
// store the value but cannot apply it). Reporting a bare success there would be
// the "says it worked, nothing happened" shape this repo has shipped before.
func argueSetMessage(line string, supported bool) string {
	if supported {
		return "argue set to: " + line
	}
	return "argue stored, but NOT applied: the PEB command-line rewrite is Windows-only and this host is not Windows"
}

// argueReadMessage is the matching read-back. On an unsupported platform the
// stored value still shows — an operator must be able to see what is set — with
// the caveat attached, so "unset" and "set but inert" cannot be confused.
func argueReadMessage(current string, supported bool) string {
	msg := "argue: unset (children expose their real command line)"
	if current != "" {
		msg = "argue: " + current
	}
	if !supported {
		msg += " — note: the PEB rewrite is Windows-only, so this value applies to nothing on this host"
	}
	return msg
}

func handleSetArgue(task Task, res *TaskResult) {
	line := strings.TrimSpace(task.Command)
	if line == "" {
		res.Output = argueReadMessage(currentArgue(), argueSupported)
		return
	}
	if strings.EqualFold(line, "clear") || strings.EqualFold(line, "reset") || line == "-" {
		setArgue("")
		res.Output = "argue cleared"
		return
	}
	setArgue(line)
	res.Output = argueSetMessage(line, argueSupported)
}
