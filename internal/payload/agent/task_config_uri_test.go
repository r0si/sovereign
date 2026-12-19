package main

import (
	"testing"
)

// TestGetActiveBeaconURISingle verifies the compiled URI is used unless a
// runtime override (profile_rotate / config_push) is set.
func TestGetActiveBeaconURISingle(t *testing.T) {
	prevBase := BeaconURI
	prevOverride := configOverrides.beaconURI
	defer func() {
		BeaconURI = prevBase
		configOverrides.beaconURI = prevOverride
	}()

	BeaconURI = "/primary"
	configOverrides.beaconURI = ""
	if got := getActiveBeaconURIFromConfig(); got != "/primary" {
		t.Fatalf("base = %s, want /primary", got)
	}
	configOverrides.beaconURI = "/override"
	if got := getActiveBeaconURIFromConfig(); got != "/override" {
		t.Fatalf("override = %s, want /override", got)
	}
}
