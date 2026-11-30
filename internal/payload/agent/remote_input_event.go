package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// remoteInputEvent is the operator-side wire shape of one remote-control
// event, shared by every platform so the server contract is parsed once.
//
//	move          x,y
//	click         x,y [count] [mods]        left button
//	click_right   x,y [count] [mods]
//	click_middle  x,y [count] [mods]
//	mouse_down    x,y [button] [mods]
//	mouse_up      x,y [button] [mods]
//	wheel         x,y delta
//	key           key [mods]
//	key_down      key [mods]
//	key_up        key [mods]
type remoteInputEvent struct {
	Type   string   `json:"type"`
	X      int      `json:"x"`
	Y      int      `json:"y"`
	Key    string   `json:"key"`
	Count  int      `json:"count"`
	Delta  int      `json:"delta"`
	Mods   []string `json:"mods"`
	Button string   `json:"button"`
}

// parseRemoteInputEvent decodes and canonicalises the event type. The payload
// used to be treated as literal text on Linux and macOS, so a move typed the
// JSON into the focused window instead of moving the pointer.
func parseRemoteInputEvent(payload string) (remoteInputEvent, error) {
	var ev remoteInputEvent
	if err := json.Unmarshal([]byte(payload), &ev); err != nil {
		return ev, fmt.Errorf("remote_input: invalid json: %w", err)
	}
	ev.Type = strings.ToLower(strings.TrimSpace(ev.Type))
	return ev, nil
}

// normalizeRemoteInputMods lowercases, trims and de-duplicates a modifier
// list. Names the platform does not know are dropped: the server validates
// them, and a hand-written task must not smuggle in an arbitrary key.
func normalizeRemoteInputMods(mods []string) []string {
	if len(mods) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(mods))
	out := make([]string, 0, len(mods))
	for _, mod := range mods {
		mod = strings.ToLower(strings.TrimSpace(mod))
		switch mod {
		case "ctrl", "alt", "shift", "meta":
		default:
			continue
		}
		if seen[mod] {
			continue
		}
		seen[mod] = true
		out = append(out, mod)
	}
	return out
}

// heldInputState tracks transitions that must be released when a signaling
// socket disappears or the operator explicitly sends input_release.
type heldInputState struct {
	mu      sync.Mutex
	keys    map[string]struct{}
	buttons map[string]struct{}
}

func (h *heldInputState) recordKey(key string, down bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.keys == nil {
		h.keys = make(map[string]struct{})
	}
	key = strings.ToLower(strings.TrimSpace(key))
	if key == "" {
		return
	}
	if down {
		h.keys[key] = struct{}{}
	} else {
		delete(h.keys, key)
	}
}

func (h *heldInputState) recordButton(button string, down bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.buttons == nil {
		h.buttons = make(map[string]struct{})
	}
	button = strings.ToLower(strings.TrimSpace(button))
	if button == "" {
		button = "left"
	}
	if down {
		h.buttons[button] = struct{}{}
	} else {
		delete(h.buttons, button)
	}
}

func (h *heldInputState) releaseAll() (keys, buttons []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	keys = make([]string, 0, len(h.keys))
	for key := range h.keys {
		keys = append(keys, key)
	}
	buttons = make([]string, 0, len(h.buttons))
	for button := range h.buttons {
		buttons = append(buttons, button)
	}
	sort.Strings(keys)
	sort.Strings(buttons)
	h.keys = nil
	h.buttons = nil
	return keys, buttons
}

// mergeRemoteInputMods unions two modifier lists, keeping the first list's
// order. Only the Windows dispatcher needs it (VkKeyScanW reports the layout
// modifiers), so it lives there: a helper used only by a build-tagged file is
// "unused" in the Linux lint job and would fail the build.
