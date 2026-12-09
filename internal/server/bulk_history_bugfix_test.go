package server

import (
	"testing"
	"time"
)

// TestBulkHistoryIdsStayUniqueAcrossTheRing pins the row identity the console keys
// its "recent bulk ops" list by. Deriving the id from len(history)+1 handed every
// row the same id once the ring filled (trim to maxBulkHistory-1, then id =
// maxBulkHistory forever), so React saw duplicate keys and could reuse the wrong
// row for a command.
func TestBulkHistoryIdsStayUniqueAcrossTheRing(t *testing.T) {
	s := mustTenantServer(t)

	seen := make(map[int]struct{}, maxBulkHistory+10)
	for i := 0; i < maxBulkHistory+10; i++ {
		s.pushBulkResult(BulkResult{
			TenantID:  1,
			Timestamp: time.Now(),
			Command:   "whoami",
			TaskType:  "shell",
			Created:   1,
		})
	}

	s.bulkHistoryMu.Lock()
	defer s.bulkHistoryMu.Unlock()
	if len(s.bulkHistory) != maxBulkHistory {
		t.Fatalf("history holds %d rows, want the ring cap %d", len(s.bulkHistory), maxBulkHistory)
	}
	for _, r := range s.bulkHistory {
		if r.ID <= 0 {
			t.Fatalf("row has no id: %+v", r)
		}
		if _, dup := seen[r.ID]; dup {
			t.Fatalf("duplicate row id %d across the ring", r.ID)
		}
		seen[r.ID] = struct{}{}
	}
	// The newest row must sort after the oldest one, which is what a monotonic id
	// buys a client that merges pages.
	if s.bulkHistory[0].ID >= s.bulkHistory[len(s.bulkHistory)-1].ID {
		t.Fatalf("ids are not monotonic: first=%d last=%d", s.bulkHistory[0].ID, s.bulkHistory[len(s.bulkHistory)-1].ID)
	}
}
