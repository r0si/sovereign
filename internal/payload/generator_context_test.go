package payload

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"
)

func TestBuildContextExportedGeneratorsCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cfg := ImplantConfig{Architecture: "amd64"}
	stagerCfg := StagerConfig{Architecture: "amd64"}
	fetch := StagerFetch{}
	for _, tc := range []struct {
		name string
		call func() error
	}{
		{"windows-exe", func() error { _, err := GenerateWindowsEXE(ctx, cfg, t.TempDir()); return err }},
		{"windows-dll", func() error { _, err := GenerateWindowsDLL(ctx, cfg, t.TempDir()); return err }},
		{"linux-elf", func() error { _, err := GenerateLinuxELF(ctx, cfg, t.TempDir()); return err }},
		{"macos", func() error { _, err := GenerateMacOS(ctx, cfg, t.TempDir()); return err }},
		{"stage2", func() error { _, err := GenerateStagerStage2(ctx, stagerCfg, t.TempDir()); return err }},
		{"stage2-linux", func() error { _, err := GenerateStagerStage2Linux(ctx, stagerCfg, t.TempDir()); return err }},
		{"token-stager", func() error { _, err := GenerateTokenStager(ctx, cfg, t.TempDir(), fetch); return err }},
		{"token-stager-linux", func() error { _, err := GenerateTokenStagerLinux(ctx, cfg, t.TempDir(), fetch); return err }},
		{"donut", func() error { _, err := GenerateDonutShellcode(ctx, DonutConfig{}); return err }},
		{"packer-artifact", func() error {
			_, _, err := BuildArtifact(ctx, BuildArtifactRequest{OutputType: "raw"}, t.TempDir())
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.call(); !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled generator error = %v, want context.Canceled", err)
			}
		})
	}
}

func TestBuildContextInternalStepsCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, tc := range []struct {
		name string
		call func() error
	}{
		{"prepare-module", func() error {
			return prepareAgentModule(ctx, "missing-go", t.TempDir(), "windows", false, agentBuildPlan{}, false)
		}},
		{"tidy", func() error { return runGoModTidy(ctx, "missing-go", t.TempDir(), false) }},
		{"binary", func() error {
			return buildAgentBinary(ctx, "missing-go", t.TempDir(), "", filepathForBuildContext(t), false, "windows", "amd64", "", "", false, false)
		}},
		{"binary-dll", func() error {
			return buildAgentBinaryDLL(ctx, "missing-go", t.TempDir(), "", filepathForBuildContext(t), false, "windows", "amd64", "", "", false, false)
		}},
		{"upx", func() error {
			return maybeCompressUPX(ctx, filepathForBuildContext(t), ImplantConfig{UPX: true}, "exe")
		}},
		{"token-stager", func() error {
			_, err := buildTokenStager(ctx, ImplantConfig{}, t.TempDir(), StagerFetch{}, "windows")
			return err
		}},
		{"loader-exe", func() error {
			_, err := buildLoaderEXE(ctx, t.TempDir(), nil, nil, EncodeXOR, "thread")
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.call(); !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled build step error = %v, want context.Canceled", err)
			}
		})
	}
}

func TestBuildContextFinalizePEBetweenStages(t *testing.T) {
	for _, cancelAt := range []int{3, 4, 5} {
		t.Run(strconv.Itoa(cancelAt), func(t *testing.T) {
			path := writeTestPE(t, makePE(t, 0x8664, true))
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			ctx := &cancelOnCheckContext{Context: context.Background(), cancelAt: cancelAt}
			err = finalizePE(ctx, path, ImplantConfig{
				PETimestampMode: "random",
				PESectionMode:   "random",
				PEImportMode:    "none",
			}, "amd64")
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("finalizePE cancellation error = %v, want context.Canceled", err)
			}
			after, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(after, before) {
				t.Fatal("finalizePE wrote the PE after cancellation between stages")
			}
		})
	}
}

func TestBuildContextFinalizePEAfterWrite(t *testing.T) {
	path := writeTestPE(t, makePEWith(t, 0x8664, true, testPEOptions{Timestamp: 0x5F112233, DebugDir: true}))
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := &cancelOnCheckContext{Context: context.Background(), cancelAt: 6}
	if err := finalizePE(ctx, path, ImplantConfig{PESectionMode: "random"}, "amd64"); !errors.Is(err, context.Canceled) {
		t.Fatalf("finalizePE post-write cancellation error = %v, want context.Canceled", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(after, before) {
		t.Fatal("finalizePE did not reach its write stage")
	}
}

func TestBuildContextSubprocessCancellation(t *testing.T) {
	realGo := getGoCmd()
	if realGo == "" {
		t.Skip("Go toolchain is required to build the fake blocking executable")
	}
	dir := t.TempDir()
	sourcePath := filepath.Join(dir, "fake_go.go")
	source := `package main

import (
	"os"
	"time"
)

func main() {
	if marker := os.Getenv("FAKE_GO_MARKER"); marker != "" {
		_ = os.WriteFile(marker, []byte("started"), 0600)
	}
	for {
		time.Sleep(time.Hour)
	}
}
`
	if err := os.WriteFile(sourcePath, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	fakeGo := filepath.Join(dir, "fake-go")
	if runtime.GOOS == "windows" {
		fakeGo += ".exe"
	}
	buildCtx, buildCancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer buildCancel()
	build := exec.CommandContext(buildCtx, realGo, "build", "-o", fakeGo, sourcePath)
	build.Dir = dir
	build.Env = goToolchainEnv(false)
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build fake go helper: %v\n%s", err, output)
	}

	marker := filepath.Join(dir, "started")
	t.Setenv("GO_BINARY", fakeGo)
	t.Setenv("FAKE_GO_MARKER", marker)
	goCmdCache.mu.Lock()
	oldValue, oldAt := goCmdCache.value, goCmdCache.at
	goCmdCache.at = time.Time{}
	goCmdCache.mu.Unlock()
	t.Cleanup(func() {
		goCmdCache.mu.Lock()
		goCmdCache.value, goCmdCache.at = oldValue, oldAt
		goCmdCache.mu.Unlock()
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := GenerateWindowsEXE(ctx, ImplantConfig{
			Architecture: "amd64",
			C2URL:        "http://127.0.0.1:8080",
			Protocol:     "http",
			Interval:     5,
			Jitter:       10,
			Filename:     "cancel-test",
		}, t.TempDir())
		done <- err
	}()

	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	startDeadline := time.NewTimer(5 * time.Second)
	defer startDeadline.Stop()
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		select {
		case <-ticker.C:
		case err := <-done:
			t.Fatalf("generator returned before fake go started: %v", err)
		case <-startDeadline.C:
			cancel()
			select {
			case <-done:
			case <-time.After(2 * time.Second):
			}
			t.Fatal("fake go did not start")
		}
	}

	canceledAt := time.Now()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled generator error = %v, want context.Canceled", err)
		}
		if elapsed := time.Since(canceledAt); elapsed > 2*time.Second {
			t.Fatalf("fake go child did not exit promptly: %s", elapsed)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("generator did not return after canceling the fake go child")
	}
}

func TestBuildContextLNKZipFailureCleanup(t *testing.T) {
	dir := t.TempDir()
	outPath := filepath.Join(dir, "agent.exe")
	if err := os.WriteFile(outPath, []byte("fake executable"), 0600); err != nil {
		t.Fatal(err)
	}
	readFailure := errors.New("injected LNK read failure")
	reads := 0
	readFile := func(path string) ([]byte, error) {
		reads++
		if reads == 2 {
			return nil, readFailure
		}
		return os.ReadFile(path)
	}
	_, err := buildWindowsLNKZip(context.Background(), outPath, dir, ImplantConfig{Filename: "agent.exe"}, readFile)
	if !errors.Is(err, readFailure) {
		t.Fatalf("LNK ZIP error = %v, want injected read failure", err)
	}
	if reads != 2 {
		t.Fatalf("read count = %d, want EXE then LNK", reads)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("failed LNK bundle left artifacts: %v", entries)
	}
}

type cancelOnCheckContext struct {
	context.Context
	checks   int
	cancelAt int
}

func (c *cancelOnCheckContext) Err() error {
	c.checks++
	if c.checks >= c.cancelAt {
		return context.Canceled
	}
	return nil
}

func filepathForBuildContext(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "agent.exe")
}
