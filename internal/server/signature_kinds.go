package server

import (
	"github.com/r0si/sovereign/internal/auditchain"
)

// The objects this system calls a "signature", named so a response can say which one it means.
const (
	// auditSignatureKind is the hash chain plus Ed25519 row signatures when enabled; legacy rows remain unkeyed hash-only.
	auditSignatureKind = auditchain.SignatureKind

	// failureSignatureKind is the normalised error shape. It is not a cryptographic signature at all.
	failureSignatureKind = "failure shape: normalised error text with paths, ids and digits collapsed - not a cryptographic signature"
)
