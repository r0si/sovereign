#!/usr/bin/env bash
# Verify a cross-compiled server binary without executing foreign architectures.
set -euo pipefail

if [ "$#" -ne 4 ]; then
  echo "usage: $0 <binary> <goos> <goarch> <version>" >&2
  exit 2
fi
bin=$1
goos=$2
goarch=$3
version=$4
case "$goos/$goarch" in
  linux/amd64|linux/arm64|windows/amd64|windows/arm64) ;;
  *) echo "unsupported release platform: $goos/$goarch" >&2; exit 2 ;;
esac
test -s "$bin" || { echo "missing or empty binary: $bin" >&2; exit 1; }

format=$(file -b "$bin")
case "$goos" in
  linux)
    grep -q 'ELF 64-bit LSB' <<<"$format" || { echo "not a linux ELF binary: $format" >&2; exit 1; }
    ;;
  windows)
    grep -q 'PE32+ executable' <<<"$format" || { echo "not a Windows PE32+ binary: $format" >&2; exit 1; }
    ;;
esac
case "$goarch" in
  amd64)
    grep -Eq 'x86-64|X86-64' <<<"$format" || { echo "wrong binary architecture: $format" >&2; exit 1; }
    ;;
  arm64)
    grep -Eiq 'aarch64|arm64' <<<"$format" || { echo "wrong binary architecture: $format" >&2; exit 1; }
    ;;
esac

metadata=$(go version -m "$bin")
grep -Fq "GOOS=$goos" <<<"$metadata" || { echo "GOOS stamp missing" >&2; exit 1; }
grep -Fq "GOARCH=$goarch" <<<"$metadata" || { echo "GOARCH stamp missing" >&2; exit 1; }
# Stripped Go binaries retain the exact -X ServerVersion string in .rodata even
# when this Linux runner cannot execute the Windows or ARM64 artifact.
LC_ALL=C grep -aFq -- "$version" "$bin" || { echo "version stamp missing: $version" >&2; exit 1; }
if [ "$goos/$goarch" = linux/amd64 ]; then
  chmod +x "$bin"
  reported=$("$bin" -version)
  test "$reported" = "$version" || {
    echo "version mismatch: binary reports [$reported], expected [$version]" >&2
    exit 1
  }
fi
printf 'verified binary: %s/%s %s (%s)\n' "$goos" "$goarch" "$version" "$format"
