package payload

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/r0si/sovereign/pkg/winproc"
)

const (
	fingerprintUnavailable = "unavailable"
	fingerprintMissing     = "missing"
)

var (
	sourceFingerprintOnce  sync.Once
	sourceFingerprintValue string
)

// SourceFingerprint identifies the complete embedded payload source and assets.
// It is immutable for the life of the process, including an unavailable result.
func SourceFingerprint() string {
	sourceFingerprintOnce.Do(func() {
		value, err := sourceFingerprint(payloadFS, iconsFS, win7shimFS)
		if err != nil {
			value = fingerprintUnavailable
		}
		sourceFingerprintValue = value
	})
	return sourceFingerprintValue
}

type fingerprintedSource struct {
	path string
	data []byte
}

func sourceFingerprint(filesystems ...fs.FS) (string, error) {
	var files []fingerprintedSource
	for _, filesystem := range filesystems {
		if filesystem == nil {
			return "", fmt.Errorf("nil source filesystem")
		}
		err := fs.WalkDir(filesystem, ".", func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				return nil
			}
			data, err := fs.ReadFile(filesystem, path)
			if err != nil {
				return err
			}
			files = append(files, fingerprintedSource{path: path, data: data})
			return nil
		})
		if err != nil {
			return "", err
		}
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].path < files[j].path })

	h := sha256.New()
	for _, file := range files {
		writeFingerprintBytes(h, []byte(file.path))
		writeFingerprintBytes(h, file.data)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ModuleGraphFingerprint identifies the root module files in their fixed
// go.mod/go.sum order. A missing file has its own literal marker; other read
// failures make the fingerprint unavailable.
func ModuleGraphFingerprint() string {
	root, err := sovereignModuleRoot()
	if err != nil {
		return fingerprintUnavailable
	}
	value, err := moduleGraphFingerprint(root)
	if err != nil {
		return fingerprintUnavailable
	}
	return value
}

func moduleGraphFingerprint(root string) (string, error) {
	h := sha256.New()
	for _, name := range []string{"go.mod", "go.sum"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			if !os.IsNotExist(err) {
				return "", err
			}
			data = []byte(fingerprintMissing)
		}
		writeFingerprintBytes(h, data)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// GoToolchainFingerprint returns the resolved toolchain's version string.
func GoToolchainFingerprint() string {
	goCmd := getGoCmd()
	if goCmd == "" {
		return fingerprintUnavailable
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	goVersionCmd := exec.CommandContext(ctx, goCmd, "version")
	winproc.HideConsole(goVersionCmd)
	out, err := goVersionCmd.Output()
	if err != nil || ctx.Err() != nil {
		return fingerprintUnavailable
	}
	version := strings.TrimSpace(string(out))
	if version == "" {
		return fingerprintUnavailable
	}
	return version
}

// GarbleFingerprint hashes the resolved garble executable. An uninstalled
// toolchain is distinct from an installed executable that cannot be read.
func GarbleFingerprint() string {
	garbleCmd := getGarbleCmd()
	if garbleCmd == "" {
		return fingerprintMissing
	}
	value, err := executableFingerprint(garbleCmd)
	if err != nil {
		return fingerprintUnavailable
	}
	return value
}

// UPXFingerprint hashes the upx executable found on PATH.
func UPXFingerprint() string {
	upxPath, err := exec.LookPath("upx")
	if err != nil {
		return fingerprintMissing
	}
	value, err := executableFingerprint(upxPath)
	if err != nil {
		return fingerprintUnavailable
	}
	return value
}

func executableFingerprint(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	h := sha256.New()
	if _, err := io.Copy(h, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func writeFingerprintBytes(h hash.Hash, data []byte) {
	var size [8]byte
	binary.BigEndian.PutUint64(size[:], uint64(len(data)))
	_, _ = h.Write(size[:])
	_, _ = h.Write(data)
}
