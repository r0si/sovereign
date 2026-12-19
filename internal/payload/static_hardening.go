package payload

import (
	"fmt"
	"os"
	"sync"

	"github.com/r0si/zshell/internal/hardening"
)

// hardeningReports remembers the measured scrub result per generated artifact
// so the server can attach it to the build job without re-parsing the binary.
var hardeningReports sync.Map // path -> hardening.Report

// hardenStaticFootprint scrubs Go build-info markers, the linker build ID and
// embedded Go version strings from the final artifact bytes. Must run after
// every byte-rewriting step that would reintroduce the markers (go build, UPX)
// and before Authenticode signing and the self-check hash patch, both of which
// must cover the final bytes.
func hardenStaticFootprint(path string) (hardening.Report, error) {
	rep, err := hardening.CleanGoFingerprintsFile(path)
	if err != nil {
		return hardening.Report{}, fmt.Errorf("static footprint scrub: %w", err)
	}
	hardeningReports.Store(path, rep)
	return rep, nil
}

// TakeHardeningReport returns the measured scrub report recorded for path by
// this process. Cache hits and caller-restored artifacts may not have one.
func TakeHardeningReport(path string) (hardening.Report, bool) {
	v, ok := hardeningReports.Load(path)
	if !ok {
		return hardening.Report{}, false
	}
	rep, ok := v.(hardening.Report)
	return rep, ok
}

// RememberHardeningReport lets the server re-attach a report to a new path
// (materialized cached artifacts keep the same bytes as the built artifact).
func RememberHardeningReport(path string, rep hardening.Report) {
	if path != "" {
		hardeningReports.Store(path, rep)
	}
}

// GoFingerprintScrubbed reports whether data has no Go build-info magic and no
// goX.Y version strings left; used for artifacts restored from the build cache
// whose original scrub counters are no longer in memory.
func GoFingerprintScrubbed(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return hardening.BuildInfoMagicZeroed(data) && hardening.GoVersionCount(data) == 0
}
