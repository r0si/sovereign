#!/usr/bin/env bash
# Verify every checksum and detached signature using the public key derived
# from the release seed. The seed itself is never passed to sign-release.
set -euo pipefail

if [ "$#" -lt 1 ]; then
  echo "usage: $0 <checksum-file> [...]" >&2
  exit 2
fi
if [[ ! "${RELEASE_SIGNING_KEY:-}" =~ ^[0-9a-fA-F]{64}$ ]]; then
  echo "RELEASE_SIGNING_KEY must be a 64-hex-character Ed25519 seed" >&2
  exit 1
fi
# PKCS#8 Ed25519 private-key DER prefix followed by the raw 32-byte seed.
# Exporting as SubjectPublicKeyInfo leaves the raw public key in its last 32 bytes.
pubkey=$({
  printf '302e020100300506032b657004220420'
  printf '%s' "$RELEASE_SIGNING_KEY" | xxd -r -p
} | openssl pkey -inform DER -pubout -outform DER | tail -c 32 | xxd -p -c 256)
[[ "$pubkey" =~ ^[0-9a-f]{64}$ ]] || { echo "failed to derive release public key" >&2; exit 1; }

for checksum in "$@"; do
  test -s "$checksum" || { echo "missing checksum: $checksum" >&2; exit 1; }
  test -s "$checksum.sig" || { echo "missing signature: $checksum.sig" >&2; exit 1; }
  base=$(basename "$checksum")
  name=${base%.sha256}
  [[ "$name" != "$base" ]] || { echo "checksum file must end in .sha256: $checksum" >&2; exit 1; }
  awk -v name="$name" '
    NF != 2 || $1 !~ /^[0-9a-f]{64}$/ || $2 != name { bad=1 }
    END { if (bad || NR != 1) exit 1 }
  ' "$checksum" || { echo "checksum must contain exactly one bare-file entry: $checksum" >&2; exit 1; }
  (cd "$(dirname "$checksum")" && sha256sum -c "$name.sha256")
done

GOOS="$(go env GOHOSTOS)" GOARCH="$(go env GOHOSTARCH)" \
  go run ./cmd/sign-release -verify -key "$pubkey" "$@"
