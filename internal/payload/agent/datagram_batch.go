package main

import (
	"encoding/json"
	"fmt"

	"github.com/r0si/sovereign/pkg/protocol"
)

// Datagram framing caps a complete envelope at 256 KiB. AES-GCM plus base64
// expands plaintext by roughly one third, so keep request plaintext comfortably
// below that cap and leave the remainder for envelope JSON and transport cover.
const maxDatagramBeaconPlaintext = 180 * 1024

// fitDatagramResults selects the largest ordered result prefix that fits one
// datagram beacon. The caller keeps the withheld tail queued for the next
// encrypted frame; task acknowledgements and control fields remain in this
// frame so task delivery does not stall behind a large result.
func fitDatagramResults(req BeaconRequest, results []TaskResult) ([]TaskResult, []TaskResult, error) {
	base := req
	base.Results = nil
	base.SocksData = nil
	base.RelayedFrames = nil
	baseBytes, err := json.Marshal(base)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal datagram beacon base: %w", err)
	}
	// Reserve the JSON key/array overhead added when results is non-empty.
	used := len(baseBytes) + 64
	if used >= maxDatagramBeaconPlaintext {
		return nil, nil, fmt.Errorf("datagram beacon control payload is %d bytes, limit %d", len(baseBytes), maxDatagramBeaconPlaintext)
	}
	for i, result := range results {
		encoded, err := json.Marshal(result)
		if err != nil {
			return nil, nil, fmt.Errorf("marshal datagram result %d: %w", i, err)
		}
		add := len(encoded)
		if i > 0 {
			add++
		}
		if used+add > maxDatagramBeaconPlaintext {
			return results[:i], results[i:], nil
		}
		used += add
	}
	return results, nil, nil
}

type datagramTunnelRemainder struct {
	socks          []socksFrame
	droppedSocks   []socksFrame
	relayed        []protocol.RelayedFrame
	droppedRelayed int
}

// fitDatagramTunnelFrames selects ordered SOCKS and relayed-frame prefixes in
// the space left after results. A frame that cannot fit even in an otherwise
// empty datagram is dropped so later frames can make progress; a frame that
// merely exceeds the remaining space retains the entire suffix for next time.
func fitDatagramTunnelFrames(req *BeaconRequest) (datagramTunnelRemainder, error) {
	var remainder datagramTunnelRemainder
	base := *req
	base.SocksData = nil
	base.RelayedFrames = nil
	baseBytes, err := json.Marshal(base)
	if err != nil {
		return remainder, fmt.Errorf("marshal datagram tunnel base: %w", err)
	}
	if len(baseBytes) >= maxDatagramBeaconPlaintext {
		return remainder, fmt.Errorf("datagram beacon control payload is %d bytes, limit %d", len(baseBytes), maxDatagramBeaconPlaintext)
	}

	used := len(baseBytes)
	socks, withheldSocks, droppedSocks, err := fitDatagramItems(req.SocksData, &used, "socks_data", len(baseBytes), true, func(frame socksFrame) ([]byte, error) {
		return json.Marshal(frame)
	})
	if err != nil {
		return remainder, err
	}
	req.SocksData = socks
	remainder.socks = withheldSocks
	remainder.droppedSocks = droppedSocks

	withRelayed := *req
	withRelayed.RelayedFrames = nil
	relayedBaseBytes, err := json.Marshal(withRelayed)
	if err != nil {
		return remainder, fmt.Errorf("marshal datagram relayed base: %w", err)
	}
	used = len(relayedBaseBytes)
	relayed, withheldRelayed, droppedRelayed, err := fitDatagramItems(req.RelayedFrames, &used, "relayed_frames", len(baseBytes), true, func(frame protocol.RelayedFrame) ([]byte, error) {
		return json.Marshal(frame)
	})
	if err != nil {
		return remainder, err
	}
	req.RelayedFrames = relayed
	remainder.relayed = withheldRelayed
	remainder.droppedRelayed = len(droppedRelayed)
	if len(droppedRelayed) > 0 && Debug {
		fmt.Printf("[p2p] dropped %d relayed frame(s) that cannot fit a datagram beacon\n", len(droppedRelayed))
	}
	return remainder, nil
}

func datagramArrayOverhead(field string) int {
	return len(field) + len(`,"":[]`)
}

func fitDatagramItems[T any](items []T, used *int, field string, minimumBase int, dropOversized bool, marshal func(T) ([]byte, error)) (kept, withheld, dropped []T, err error) {
	keptCount := 0
	for i, item := range items {
		encoded, err := marshal(item)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("marshal datagram %s frame %d: %w", field, i, err)
		}
		add := len(encoded)
		if keptCount > 0 {
			add++
		}
		overhead := 0
		if keptCount == 0 {
			overhead = datagramArrayOverhead(field)
			add += overhead
		}
		if *used+add > maxDatagramBeaconPlaintext {
			if dropOversized && minimumBase+overhead+len(encoded) > maxDatagramBeaconPlaintext {
				if dropped == nil {
					kept = make([]T, 0, i)
					kept = append(kept, items[:i]...)
				}
				dropped = append(dropped, item)
				continue
			}
			withheld = items[i:]
			break
		}
		if dropped != nil {
			kept = append(kept, item)
		}
		*used += add
		keptCount++
	}
	if dropped == nil {
		kept = items[:keptCount]
	}
	return kept, withheld, dropped, nil
}
