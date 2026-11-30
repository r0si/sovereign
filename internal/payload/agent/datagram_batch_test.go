package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestFitDatagramResultsKeepsOversizedTailQueued(t *testing.T) {
	capacity := 4
	req := BeaconRequest{UUID: "agent-a", AckTaskIDs: []uint{7, 8}, TaskCapacity: &capacity}
	results := []TaskResult{
		{TaskID: 1, Type: "shell", Output: "small"},
		{TaskID: 2, Type: "shell", Output: strings.Repeat("x", maxDatagramBeaconPlaintext)},
		{TaskID: 3, Type: "shell", Output: "tail"},
	}
	kept, withheld, err := fitDatagramResults(req, results)
	if err != nil {
		t.Fatal(err)
	}
	if len(kept) != 1 || kept[0].TaskID != 1 || len(withheld) != 2 || withheld[0].TaskID != 2 {
		t.Fatalf("unexpected batch split: kept=%+v withheld=%+v", kept, withheld)
	}
	req.Results = kept
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) > maxDatagramBeaconPlaintext {
		t.Fatalf("batch plaintext is %d bytes, limit %d", len(body), maxDatagramBeaconPlaintext)
	}
	if len(req.AckTaskIDs) != 2 {
		t.Fatal("result batching dropped task acknowledgements")
	}
}

func TestFitDatagramResultsRejectsOversizedControlPayload(t *testing.T) {
	req := BeaconRequest{UUID: "agent-a", Info: map[string]string{"hostname": strings.Repeat("h", maxDatagramBeaconPlaintext)}}
	if _, _, err := fitDatagramResults(req, nil); err == nil {
		t.Fatal("oversized control payload was accepted")
	}
}
