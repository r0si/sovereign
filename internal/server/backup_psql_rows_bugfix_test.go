package server

import (
	"strings"
	"testing"
)

// TestNormalizePsqlRowsStripsWindowsCRLF pins the portability bug that made the
// PostgreSQL scratch-restore drill fail on every Windows deployment: psql writes
// CRLF there, and the verifier compares the last field of each row verbatim, so a
// restored audit row's entry_hash carried a trailing "\r" and could never match.
func TestNormalizePsqlRowsStripsWindowsCRLF(t *testing.T) {
	const hash = "ad28085a6df1e3fd580a2ea9331fe13dc2fa5cc48c256675542876fe66262772"
	crlf := []byte("1\t1\tadmin\t" + hash + "\r\n2\t2\tadmin\t" + hash + "\r\n")

	got := string(normalizePsqlRows(crlf))
	if strings.ContainsRune(got, '\r') {
		t.Fatalf("normalized output still contains CR: %q", got)
	}
	lines := strings.Split(strings.TrimSpace(got), "\n")
	if len(lines) != 2 {
		t.Fatalf("lines = %d, want 2 (%q)", len(lines), got)
	}
	for i, line := range lines {
		fields := strings.Split(line, "\t")
		if last := fields[len(fields)-1]; last != hash {
			t.Fatalf("line %d last field = %q, want the hash without CR", i+1, last)
		}
	}
}

// TestNormalizePsqlRowsLeavesUnixOutputAlone keeps the fix from rewriting output
// that never had CRLF (the Linux runners this drill was written on).
func TestNormalizePsqlRowsLeavesUnixOutputAlone(t *testing.T) {
	in := []byte("1\tshell\t7\n2\tshell\t9\n")
	if got := normalizePsqlRows(in); string(got) != string(in) {
		t.Fatalf("unix output changed: %q", got)
	}
}
