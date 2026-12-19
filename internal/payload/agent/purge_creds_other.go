//go:build linux || darwin
// +build linux darwin

package main

// Non-Windows stub for credential_purge: the enumerated client credential
// stores are Windows locations, so every target reports an explicit error.

import "fmt"

func purgeTargetCredsPlatform(target string) (removed, failed, before int, notes string, err error) {
	return 0, 0, 0, "", fmt.Errorf("credential_purge is Windows-only (target %s)", target)
}
