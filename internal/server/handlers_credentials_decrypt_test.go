package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/config"
	"github.com/r0si/sovereign/internal/crypto"
	"github.com/r0si/sovereign/internal/db"
	"github.com/r0si/sovereign/internal/testutil"
)

// TestCredentialListReturnsDecryptedSecrets proves the vault list endpoint
// honors its contract: the AfterFind hook must decrypt Password/Hash, and
// a future "decryption storm" optimization (SkipHooks on this path) would
// silently ship ciphertext to the masked UI fields. A 5000-row benchmark
// showed decryption is not the bottleneck there (AES-GCM ~0.4% of read
// time), so there is nothing to win by breaking this.
func TestCredentialListReturnsDecryptedSecrets(t *testing.T) {
	gin.SetMode(gin.TestMode)
	crypto.InitLootEncryption(testStorageKeyHex)
	crypto.InitExtC2Encryption("0123456789abcdef0123456789abcdef")
	s := &Server{db: testutil.SetupTestDB(t), cfg: &config.Config{}}

	entry := db.CredentialEntry{
		AgentID: "a1", Domain: "corp.local", Username: "svc",
		Password: "S3cret!", Hash: "aad3b435b51404ee", Type: "cleartext", Source: "test",
	}
	if err := s.db.Create(&entry).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	s.handleCredentialsPage(c)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	for _, want := range []string{"S3cret!", "aad3b435b51404ee"} {
		if !strings.Contains(body, want) {
			t.Fatalf("response is missing decrypted %q; the list contract is broken", want)
		}
	}
}
