package server

import (
	"testing"

	"github.com/r0si/sovereign/internal/crypto"
)

// ensureExportCrypto initialises loot encryption for tests that need credential rows to
// pass the hooks. It used to live in a deleted export test; the webhook tenant test still
// seeds credentials.
func ensureExportCrypto(t *testing.T, s *Server) {
	t.Helper()
	// mustTenantServer leaves Crypto keys empty: init loot encryption so the
	// User/Credential hooks refuse plaintext storage.
	crypto.InitLootEncryption(tenantVisibilityMasterHex)
}
