package hardening

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestCleanGoFingerprintsErasesMarkersWithoutChangingLength(t *testing.T) {
	var buf bytes.Buffer
	buf.WriteString("MZ-prefix")
	buf.Write(GoFingerprintMagic)
	buf.WriteString("go1.26.12 buildinfo")
	buf.WriteString("\nGo build ID: abcdef0123456789\nsuffix go1.25.0 tail")
	origLen := buf.Len()
	origPrefix := append([]byte(nil), buf.Bytes()[:9]...)

	rep := CleanGoFingerprints(buf.Bytes())
	if buf.Len() != origLen {
		t.Fatalf("length changed: %d -> %d", origLen, buf.Len())
	}
	if rep.GoBuildInfoMagicZeroed != 1 {
		t.Fatalf("magic zeroed = %d, want 1", rep.GoBuildInfoMagicZeroed)
	}
	if rep.GoBuildIDZeroed != 1 {
		t.Fatalf("build id zeroed = %d, want 1", rep.GoBuildIDZeroed)
	}
	if rep.GoVersionStringsZeroed < 2 {
		t.Fatalf("version strings zeroed = %d, want >= 2", rep.GoVersionStringsZeroed)
	}
	if !bytes.HasPrefix(buf.Bytes(), origPrefix) {
		t.Fatal("prefix bytes must be preserved")
	}
	if !BuildInfoMagicZeroed(buf.Bytes()) {
		t.Fatal("magic still present after scrub")
	}
	if !BuildIDAbsent(buf.Bytes()) {
		t.Fatal("build ID still present after scrub")
	}
	if n := GoVersionCount(buf.Bytes()); n != 0 {
		t.Fatalf("go version strings remaining = %d, want 0", n)
	}
	if len(rep.SHA256) != 64 {
		t.Fatalf("sha256 length = %d", len(rep.SHA256))
	}
}

func TestCleanGoFingerprintsIsIdempotent(t *testing.T) {
	data := append([]byte("header "), GoFingerprintMagic...)
	data = append(data, []byte(" go1.22.3 tail")...)
	first := CleanGoFingerprints(data)
	if first.GoBuildInfoMagicZeroed != 1 || first.GoVersionStringsZeroed != 1 {
		t.Fatalf("first pass counts = %+v", first)
	}
	second := CleanGoFingerprints(data)
	if second.GoBuildInfoMagicZeroed != 0 || second.GoBuildIDZeroed != 0 || second.GoVersionStringsZeroed != 0 {
		t.Fatalf("second pass changed bytes: %+v", second)
	}
	if first.SHA256 != second.SHA256 {
		t.Fatal("idempotent scrub changed the digest")
	}
}

func TestCleanGoFingerprintsFilePreservesMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agent.bin")
	payload := append([]byte("prefix "), GoFingerprintMagic...)
	payload = append(payload, []byte(" go1.24.1 end")...)
	if err := os.WriteFile(path, payload, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := CleanGoFingerprintsFile(path); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != len(payload) {
		t.Fatalf("size changed %d -> %d", len(payload), len(out))
	}
	if !BuildInfoMagicZeroed(out) {
		t.Fatal("file still carries build-info magic")
	}
	if info, err := os.Stat(path); err == nil && info.Mode().Perm()&0100 == 0 {
		t.Fatalf("executable bit lost: %o", info.Mode().Perm())
	}
}

func TestBuildEvasionSelfCheckReportsOnlyWhatRan(t *testing.T) {
	rep := BuildEvasionSelfCheck(SelfCheckConfig{
		Profile:          "light",
		Format:           "exe",
		Platform:         "windows",
		Slim:             true,
		Modules:          SortedModules([]string{"core"}),
		PETimestampMode:  "random",
		PESectionMode:    "default",
		PEImportMode:     "none",
		PEArtifactsStrip: true,
		Signed:           false,
		Hardened:         Report{GoBuildInfoMagicZeroed: 1, GoBuildIDZeroed: 1, GoVersionStringsZeroed: 2},
	})
	if !rep.GoFingerprintScrub || rep.GoBuildInfoMagicZeroed != 1 || rep.GoBuildIDZeroed != 1 || rep.GoVersionStringsZeroed != 2 {
		t.Fatalf("scrub fields not carried: %+v", rep)
	}
	if rep.Garble || rep.UPX || rep.Signed {
		t.Fatalf("unrequested measures reported as applied: %+v", rep)
	}
	if rep.PETimestampMode != "random (applied)" {
		t.Fatalf("timestamp mode = %q", rep.PETimestampMode)
	}
	if rep.PESectionMode != "default" {
		t.Fatalf("section mode = %q, want plain default (not applied)", rep.PESectionMode)
	}
	if !rep.Slim || rep.Profile != "light" {
		t.Fatalf("profile fields wrong: %+v", rep)
	}
	if len(rep.Notes) == 0 {
		t.Fatal("honest limitation notes must be present")
	}
	if s := EncodeReport(rep); len(s) == 0 || s[0] != '{' {
		t.Fatalf("encoded report is not a JSON object: %q", s)
	}
}
