package main

import (
	"reflect"
	"testing"
)

func TestHeldInputStateTracksAndReleasesDeterministically(t *testing.T) {
	var state heldInputState
	state.recordKey("Shift", true)
	state.recordKey("ctrl", true)
	state.recordKey("ctrl", true)
	state.recordButton("right", true)
	state.recordButton("", true)
	state.recordButton("middle", true)
	state.recordKey("shift", false)
	state.recordButton("middle", false)

	keys, buttons := state.releaseAll()
	if !reflect.DeepEqual(keys, []string{"ctrl"}) {
		t.Fatalf("held keys = %v, want [ctrl]", keys)
	}
	if !reflect.DeepEqual(buttons, []string{"left", "right"}) {
		t.Fatalf("held buttons = %v, want [left right]", buttons)
	}
	keys, buttons = state.releaseAll()
	if len(keys) != 0 || len(buttons) != 0 {
		t.Fatalf("second release = %v/%v, want empty", keys, buttons)
	}
}
