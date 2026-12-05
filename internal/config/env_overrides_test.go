package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestApplyEnvOverridesCoversEveryVariable pins the supported surface one variable at
// a time. It exists because this function is now shared by the loader and the
// hot-reload path: a variable added to one and not the other is exactly the bug that
// made a reload drop data_dir, the crypto keys and the plugin trust policy.
func TestApplyEnvOverridesCoversEveryVariable(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FORGEC2_DATA_DIR", dir)
	t.Setenv("FORGEC2_JWT_SECRET", "jwt-from-env")
	t.Setenv("FORGEC2_BEACON_KEY", "beacon-from-env")
	t.Setenv("FORGEC2_EXTC2_API_TOKEN", "extc2-token-from-env")
	t.Setenv("FORGEC2_EXTC2_KEY", "extc2-from-env")
	t.Setenv("FORGEC2_BACKUP_KEY", "backup-from-env")
	t.Setenv("FORGEC2_TOTP_KEY", "totp-from-env")
	t.Setenv("FORGEC2_CSRF_KEY", "csrf-from-env")
	t.Setenv("FORGEC2_AUDIT_SIGNING_KEY", "audit-seed-from-env")
	t.Setenv("FORGEC2_AI_API_KEY", "ai-from-env")
	t.Setenv("FORGEC2_AI_PROVIDER", " CommandCode ")
	t.Setenv("FORGEC2_AI_MODEL", "deepseek/deepseek-v4.1-flash")
	t.Setenv("FORGEC2_PLUGIN_TRUSTED_KEYS", " aa , bb ,, ")
	t.Setenv("FORGEC2_PLUGINS_REQUIRE_SIGNED", "true")
	t.Setenv("FORGEC2_PLUGINS_MAX_CONCURRENT", "7")
	t.Setenv("FORGEC2_PLUGINS_MAX_CPU_SECONDS", "45")
	t.Setenv("FORGEC2_PLUGINS_MAX_WRITE_MB", "512")
	t.Setenv("FORGEC2_BACKUP_RETAIN", "9")
	t.Setenv("FORGEC2_BACKUP_SCHEDULE", "0 3 * * *")
	t.Setenv("FORGEC2_DB_PATH", "changed.db")
	t.Setenv("FORGEC2_DB_DRIVER", "postgres")
	t.Setenv("FORGEC2_DB_DSN", "postgres://x")
	t.Setenv("FORGEC2_HOST", "127.0.0.2")
	t.Setenv("FORGEC2_PORT", "9443")
	t.Setenv("FORGEC2_SLACK_BOT_TOKEN", "xoxb-from-env")

	cfg := DefaultConfig()
	ApplyEnvOverrides(cfg)

	checks := []struct {
		name string
		got  interface{}
		want interface{}
	}{
		{"data_dir", cfg.Server.DataDir, dir},
		{"jwt_secret", cfg.Server.JWTSecret, "jwt-from-env"},
		{"beacon_key", cfg.Server.BeaconKey, "beacon-from-env"},
		{"extc2_api_token", cfg.RateLimit.ExtC2.APIToken, "extc2-token-from-env"},
		{"extc2_key", cfg.Crypto.ExtC2Key, "extc2-from-env"},
		{"backup_key", cfg.Crypto.BackupKey, "backup-from-env"},
		{"totp_key", cfg.Crypto.TotpKey, "totp-from-env"},
		{"csrf_key", cfg.Crypto.CsrfKey, "csrf-from-env"},
		{"audit_signing_key", cfg.Crypto.AuditSigningKey, "audit-seed-from-env"},
		{"ai_api_key", cfg.AI.APIKey, "ai-from-env"},
		{"ai_provider", cfg.AI.Provider, "commandcode"},
		{"ai_model", cfg.AI.Model, "deepseek/deepseek-v4.1-flash"},
		{"plugin_keys", len(cfg.Plugins.TrustedKeys), 2},
		{"plugin_key_0", cfg.Plugins.TrustedKeys[0], "aa"},
		{"require_signed", cfg.Plugins.RequireSigned, true},
		{"max_concurrent", cfg.Plugins.MaxConcurrent, 7},
		{"max_cpu_seconds", cfg.Plugins.MaxCPUSeconds, 45},
		{"max_write_mb", cfg.Plugins.MaxWriteMB, 512},
		{"backup_retain", cfg.Backup.Retain, 9},
		{"backup_schedule", cfg.Backup.Schedule, "0 3 * * *"},
		{"db_path", cfg.Database.Path, "changed.db"},
		{"db_driver", cfg.Database.Driver, "postgres"},
		{"db_dsn", cfg.Database.DSN, "postgres://x"},
		{"host", cfg.Server.Host, "127.0.0.2"},
		{"port", cfg.Server.Port, 9443},
		{"slack_token", cfg.Integrations.Slack.BotToken, "xoxb-from-env"},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
}

func TestLoadUsesEnvSecretsWithoutRewritingConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	original := []byte("server:\n  jwt_secret: \"\"\n  beacon_key: \"\"\nrate_limit:\n  extc2:\n    api_token: \"\"\n")
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	secret := strings.Repeat("a", 64)
	t.Setenv("FORGEC2_JWT_SECRET", secret)
	t.Setenv("FORGEC2_BEACON_KEY", secret)
	t.Setenv("FORGEC2_EXTC2_API_TOKEN", secret)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load with environment secrets: %v", err)
	}
	if cfg.Server.JWTSecret != secret || cfg.Server.BeaconKey != secret || cfg.RateLimit.ExtC2.APIToken != secret {
		t.Fatal("environment secrets were not applied")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(original) {
		t.Fatal("Load rewrote a config whose secrets came from the environment")
	}
}

// TestApplyEnvOverridesRejectsInvalidValues keeps a typo in the environment from
// poisoning the config: invalid values leave the default in place.
func TestApplyEnvOverridesRejectsInvalidValues(t *testing.T) {
	t.Setenv("FORGEC2_PLUGINS_REQUIRE_SIGNED", "maybe")
	t.Setenv("FORGEC2_PLUGINS_MAX_CONCURRENT", "-3")
	t.Setenv("FORGEC2_BACKUP_RETAIN", "-1")
	t.Setenv("FORGEC2_PORT", "0")

	cfg := DefaultConfig()
	before := cfg.Server.Port
	ApplyEnvOverrides(cfg)

	if cfg.Plugins.RequireSigned {
		t.Error("an unparsable boolean was applied")
	}
	if cfg.Plugins.MaxConcurrent != 0 {
		t.Errorf("a negative concurrency was applied: %d", cfg.Plugins.MaxConcurrent)
	}
	if cfg.Backup.Retain != 0 {
		t.Errorf("a negative retain was applied: %d", cfg.Backup.Retain)
	}
	if cfg.Server.Port != before {
		t.Errorf("port 0 was applied: %d", cfg.Server.Port)
	}
}
