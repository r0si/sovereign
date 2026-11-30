#!/usr/bin/env bash
# Reject changed layouts, extra members and damaged/cross-platform bundles before
# any archive is attached to a GitHub Release.
set -euo pipefail

if [ "$#" -ne 4 ]; then
  echo "usage: $0 <archive> <goos> <goarch> <version>" >&2
  exit 2
fi
archive=$1
goos=$2
goarch=$3
version=$4
case "$goos/$goarch" in
  linux/amd64|linux/arm64|windows/amd64|windows/arm64) ;;
  *) echo "unsupported bundle platform: $goos/$goarch" >&2; exit 2 ;;
esac

root="sovereign-v${version}-${goos}-${goarch}"
case "$goos" in
  linux)
    [[ "$archive" == *.tar.gz ]] || { echo "linux bundle must be .tar.gz" >&2; exit 1; }
    binary=sovereign-server
    extra=start.sh
    ;;
  windows)
    [[ "$archive" == *.zip ]] || { echo "Windows bundle must be .zip" >&2; exit 1; }
    binary=sovereign-server.exe
    extra=start.cmd
    ;;
esac

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
printf '%s\n' "$root/" "$root/LICENSE" "$root/QUICKSTART.txt" \
  "$root/config.example.yaml" "$root/$binary" "$root/$extra" | sort > "$tmp/expected"
if [[ "$archive" == *.zip ]]; then
  zipinfo -1 "$archive" > "$tmp/actual.raw"
  unzip -q "$archive" -d "$tmp/unpacked"
else
  tar -tzf "$archive" > "$tmp/actual.raw"
  tar -xzf "$archive" -C "$tmp/unpacked" --no-same-owner --no-same-permissions
fi
tr -d '\r' < "$tmp/actual.raw" | sort > "$tmp/actual"
if [ -n "$(uniq -d "$tmp/actual")" ] || ! diff -u "$tmp/expected" "$tmp/actual"; then
  echo "bundle member set is not exact: $archive" >&2
  exit 1
fi
# The exact member list excludes symlinks, but keep this assertion next to the
# extraction so a future archive tool cannot turn a listed path into a link.
test -f "$tmp/unpacked/$root/$binary"
test ! -L "$tmp/unpacked/$root/$binary"
for member in LICENSE QUICKSTART.txt config.example.yaml "$extra"; do
  test -f "$tmp/unpacked/$root/$member"
  test ! -L "$tmp/unpacked/$root/$member"
done
if [ "$goos" = linux ]; then
  test -x "$tmp/unpacked/$root/$binary"
  test -x "$tmp/unpacked/$root/$extra"
fi

bash "$(dirname "$0")/verify-release-binary.sh" \
  "$tmp/unpacked/$root/$binary" "$goos" "$goarch" "$version"
printf 'verified bundle: %s\n' "$archive"
