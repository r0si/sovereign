package payload

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestSourceFingerprintDeterministic(t *testing.T) {
	first := SourceFingerprint()
	if second := SourceFingerprint(); second != first {
		t.Fatalf("SourceFingerprint changed: %q != %q", first, second)
	}
	assertFingerprintHex(t, first)

	got, err := sourceFingerprint(
		fstest.MapFS{"same": &fstest.MapFile{Data: []byte("first")}, "z": &fstest.MapFile{Data: []byte("last")}},
		fstest.MapFS{"a": &fstest.MapFile{Data: []byte("a")}, "same": &fstest.MapFile{Data: []byte("second")}},
	)
	if err != nil {
		t.Fatal(err)
	}
	want := expectedFingerprint(t, []fingerprintField{
		{path: "a", data: []byte("a")},
		{path: "same", data: []byte("first")},
		{path: "same", data: []byte("second")},
		{path: "z", data: []byte("last")},
	})
	if got != want {
		t.Fatalf("source fingerprint = %q, want lexical encoding %q", got, want)
	}
}

func TestSourceFingerprintFailures(t *testing.T) {
	if _, err := sourceFingerprint(openFailureFS{}); err == nil {
		t.Fatal("walk failure must make the source fingerprint unavailable")
	}
	filesystem := readFailureFS{FS: fstest.MapFS{"bad": &fstest.MapFile{Data: []byte("unreadable")}}}
	if _, err := sourceFingerprint(filesystem); err == nil {
		t.Fatal("read failure must make the source fingerprint unavailable")
	}
}

func TestModuleGraphFingerprintChanges(t *testing.T) {
	root := t.TempDir()
	goMod := []byte("module example.test/agent\n\ngo 1.26\n")
	if err := os.WriteFile(filepath.Join(root, "go.mod"), goMod, 0600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)

	withoutSum := ModuleGraphFingerprint()
	assertFingerprintHex(t, withoutSum)
	want := expectedFingerprint(t, []fingerprintField{
		{data: goMod},
		{data: []byte(fingerprintMissing)},
	})
	if withoutSum != want {
		t.Fatalf("missing go.sum fingerprint = %q, want %q", withoutSum, want)
	}
	if again := ModuleGraphFingerprint(); again != withoutSum {
		t.Fatalf("unchanged module graph fingerprint = %q, want %q", again, withoutSum)
	}

	goSum := []byte("example.test/dependency v1.0.0 h1:example\n")
	if err := os.WriteFile(filepath.Join(root, "go.sum"), goSum, 0600); err != nil {
		t.Fatal(err)
	}
	withSum := ModuleGraphFingerprint()
	if withSum == withoutSum {
		t.Fatal("adding go.sum did not change the module graph fingerprint")
	}
	want = expectedFingerprint(t, []fingerprintField{{data: goMod}, {data: goSum}})
	if withSum != want {
		t.Fatalf("complete module graph fingerprint = %q, want %q", withSum, want)
	}

	if err := os.Remove(filepath.Join(root, "go.mod")); err != nil {
		t.Fatal(err)
	}
	if got := ModuleGraphFingerprint(); got == withSum || got == withoutSum {
		t.Fatalf("missing go.mod fingerprint did not change: %q", got)
	}
}

func TestModuleGraphFingerprintReadFailure(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "go.mod"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := moduleGraphFingerprint(root); err == nil {
		t.Fatal("non-missing read error must fail the module graph fingerprint")
	}
	t.Chdir(root)
	if got := ModuleGraphFingerprint(); got != fingerprintUnavailable {
		t.Fatalf("ModuleGraphFingerprint read failure = %q, want %q", got, fingerprintUnavailable)
	}
}

func TestToolchainFingerprintStable(t *testing.T) {
	first := GoToolchainFingerprint()
	if second := GoToolchainFingerprint(); second != first {
		t.Fatalf("GoToolchainFingerprint changed: %q != %q", first, second)
	}
	if first != fingerprintUnavailable && !strings.HasPrefix(first, "go version ") {
		t.Fatalf("unexpected Go version fingerprint %q", first)
	}
}

func TestExecutableFingerprintStable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tool")
	data := []byte("deterministic executable bytes\x00\x01")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	first, err := executableFingerprint(path)
	if err != nil {
		t.Fatal(err)
	}
	second, err := executableFingerprint(path)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("executable fingerprint changed: %q != %q", first, second)
	}
	sum := sha256.Sum256(data)
	if want := hex.EncodeToString(sum[:]); first != want {
		t.Fatalf("executable fingerprint = %q, want %q", first, want)
	}
	if _, err := executableFingerprint(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("missing executable must be a fingerprint read error")
	}
}

func TestOptionalToolFingerprintsStable(t *testing.T) {
	garble := GarbleFingerprint()
	if again := GarbleFingerprint(); again != garble {
		t.Fatalf("GarbleFingerprint changed: %q != %q", garble, again)
	}
	if garble != fingerprintMissing {
		assertFingerprintHex(t, garble)
	}
	upx := UPXFingerprint()
	if again := UPXFingerprint(); again != upx {
		t.Fatalf("UPXFingerprint changed: %q != %q", upx, again)
	}
	if upx != fingerprintMissing {
		assertFingerprintHex(t, upx)
	}
}

type fingerprintField struct {
	path string
	data []byte
}

func expectedFingerprint(t *testing.T, fields []fingerprintField) string {
	t.Helper()
	h := sha256.New()
	for _, field := range fields {
		if field.path != "" {
			writeFingerprintBytes(h, []byte(field.path))
		}
		writeFingerprintBytes(h, field.data)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func assertFingerprintHex(t *testing.T, value string) {
	t.Helper()
	if len(value) != sha256.Size*2 {
		t.Fatalf("fingerprint %q is not a full SHA-256 hex digest", value)
	}
	if _, err := hex.DecodeString(value); err != nil {
		t.Fatalf("fingerprint %q is not hexadecimal: %v", value, err)
	}
	if strings.ToLower(value) != value {
		t.Fatalf("fingerprint %q is not lowercase", value)
	}
}

type openFailureFS struct{}

func (openFailureFS) Open(string) (fs.File, error) {
	return nil, errors.New("open failed")
}

type readFailureFS struct {
	fs.FS
}

func (f readFailureFS) Open(name string) (fs.File, error) {
	if name == "bad" {
		return nil, errors.New("read failed")
	}
	return f.FS.Open(name)
}
