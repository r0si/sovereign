package main

// Tests for the P3 fast-search parser and result assembly (pure functions; run
// on every CI host).

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestFastSearchParseOptions(t *testing.T) {
	opts, err := parseFastSearchOpts(`C:\`, "*.docx, report*", "")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if opts.Root != `C:\` || len(opts.Patterns) != 2 || opts.MaxResults != fastSearchDefaultMaxResults || opts.Timeout != fastSearchDefaultTimeout {
		t.Fatalf("unexpected defaults: %+v", opts)
	}
	if _, err := parseFastSearchOpts(`C:\`, "", ""); err == nil {
		t.Fatal("empty pattern must be refused")
	}
	if _, err := parseFastSearchOpts(`C:\`, "*.exe", "max_results=999999"); err == nil {
		t.Fatal("max_results above the hard cap must be refused")
	}
	if _, err := parseFastSearchOpts(`C:\`, "*.exe", "timeout=0"); err == nil {
		t.Fatal("timeout below the floor must be refused")
	}
	if _, err := parseFastSearchOpts(`C:\`, "*.exe", "bogus=1"); err == nil {
		t.Fatal("unknown option must be refused")
	}
	opts, err = parseFastSearchOpts(`C:\`, "*.exe", "max_results=25,timeout=5")
	if err != nil || opts.MaxResults != 25 || opts.Timeout != 5*time.Second {
		t.Fatalf("valid options rejected or misparsed: %+v err=%v", opts, err)
	}
}

func TestFastSearchUSNPathReconstruction(t *testing.T) {
	// Root record (3) is the volume root; Documents (10) lives under it; the
	// matched file (11) lives under Documents.
	records := []usnRecord{
		{FileReferenceNumber: 3, ParentFileReferenceNumber: 5, Name: ".", IsDir: true},
		{FileReferenceNumber: 10, ParentFileReferenceNumber: 3, Name: "Documents", IsDir: true},
		{FileReferenceNumber: 11, ParentFileReferenceNumber: 10, Name: "report.docx"},
		{FileReferenceNumber: 12, ParentFileReferenceNumber: 10, Name: "notes.txt"},
	}
	opts := fastSearchOpts{Root: `C:\`, Patterns: []string{"*.docx"}, MaxResults: 10, Timeout: time.Second}
	out, err := buildFastSearchResult(opts, records, time.Now(), 4, false, "")
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	var res fastSearchResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if res.Method != "usn" {
		t.Fatalf("method=%q, want usn", res.Method)
	}
	if len(res.Hits) != 1 || res.Hits[0].Name != "report.docx" {
		t.Fatalf("hits=%+v", res.Hits)
	}
	if res.Hits[0].Path != `C:\Documents\report.docx` {
		t.Fatalf("path=%q, want C:\\Documents\\report.docx", res.Hits[0].Path)
	}
	if res.Hits[0].Category != "document" {
		t.Fatalf("category=%q, want document", res.Hits[0].Category)
	}
}

func TestFastSearchTruncatesAtMaxResults(t *testing.T) {
	var records []usnRecord
	records = append(records, usnRecord{FileReferenceNumber: 3, ParentFileReferenceNumber: 5, Name: ".", IsDir: true})
	for i := uint64(0); i < 20; i++ {
		records = append(records, usnRecord{FileReferenceNumber: 100 + i, ParentFileReferenceNumber: 3, Name: "x.pdf"})
	}
	opts := fastSearchOpts{Root: `C:\`, Patterns: []string{"*.pdf"}, MaxResults: 5, Timeout: time.Second}
	out, err := buildFastSearchResult(opts, records, time.Now(), len(records), false, "")
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	var res fastSearchResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(res.Hits) != 5 || !res.Truncated || res.TruncatedReason != "max_results" {
		t.Fatalf("hits=%d truncated=%v reason=%q", len(res.Hits), res.Truncated, res.TruncatedReason)
	}
}

func TestFastSearchMatchUsesFileSearchSemantics(t *testing.T) {
	if !fastSearchMatch("report.docx", []string{"*.docx"}) {
		t.Fatal("glob match failed")
	}
	if !fastSearchMatch("Q3 report.pdf", []string{"report"}) {
		t.Fatal("substring match failed")
	}
	if fastSearchMatch("notes.txt", []string{"*.docx"}) {
		t.Fatal("non-matching name matched")
	}
}

func TestFastSearchBuildNeverExceedsByteCap(t *testing.T) {
	var records []usnRecord
	records = append(records, usnRecord{FileReferenceNumber: 3, ParentFileReferenceNumber: 5, Name: ".", IsDir: true})
	longName := strings.Repeat("a", 200) + ".pdf"
	for i := uint64(0); i < 6000; i++ {
		records = append(records, usnRecord{FileReferenceNumber: 100 + i, ParentFileReferenceNumber: 3, Name: longName})
	}
	opts := fastSearchOpts{Root: `C:\`, Patterns: []string{"*.pdf"}, MaxResults: 5000, Timeout: time.Second}
	out, err := buildFastSearchResult(opts, records, time.Now(), len(records), false, "")
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if len(out) > fastSearchMaxResultBytes+64*1024 {
		t.Fatalf("result %d bytes exceeds the documented cap %d", len(out), fastSearchMaxResultBytes)
	}
}
