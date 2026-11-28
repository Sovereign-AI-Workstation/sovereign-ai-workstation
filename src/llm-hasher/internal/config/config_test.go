package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setVault(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "vault.db")
	t.Setenv("VAULT_PATH", path)
	return path
}

func TestDefaultsGenerateKeysAt0600(t *testing.T) {
	path := setVault(t)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.VaultKey) != 32 || len(cfg.TokenSecret) != 32 {
		t.Fatalf("key lengths %d/%d", len(cfg.VaultKey), len(cfg.TokenSecret))
	}
	if len(cfg.GeneratedKeys) != 2 {
		t.Errorf("GeneratedKeys = %v, want both", cfg.GeneratedKeys)
	}
	for _, suffix := range []string{".key", ".token-secret"} {
		info, err := os.Stat(path + suffix)
		if err != nil {
			t.Fatalf("stat %s: %v", suffix, err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("%s mode %o, want 600", suffix, info.Mode().Perm())
		}
	}

	// The second boot reads the same keys back and generates nothing.
	again, err := Load()
	if err != nil {
		t.Fatalf("second Load: %v", err)
	}
	if len(again.GeneratedKeys) != 0 || string(again.VaultKey) != string(cfg.VaultKey) {
		t.Error("second boot did not reuse the persisted keys")
	}
}

func TestNonLoopbackListenIsRefused(t *testing.T) {
	setVault(t)
	for _, addr := range []string{"0.0.0.0:8081", ":8081", "192.168.1.10:8081"} {
		t.Setenv("LISTEN_ADDR", addr)
		if _, err := Load(); err == nil {
			t.Errorf("LISTEN_ADDR=%s was accepted", addr)
		}
	}
}

// A typo in a security flag must not read as "false".
func TestUnrecognisedBooleanIsAnError(t *testing.T) {
	setVault(t)
	t.Setenv("PRESIDIO_REQUIRED", "ture")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "PRESIDIO_REQUIRED") {
		t.Errorf("err = %v, want a PRESIDIO_REQUIRED error", err)
	}
}

func TestPresidioRequiredNeedsAURL(t *testing.T) {
	setVault(t)
	t.Setenv("PRESIDIO_REQUIRED", "true")
	t.Setenv("PRESIDIO_URL", "")
	if _, err := Load(); err == nil {
		t.Error("PRESIDIO_REQUIRED without PRESIDIO_URL was accepted")
	}
	t.Setenv("PRESIDIO_URL", "http://127.0.0.1:5001")
	if _, err := Load(); err != nil {
		t.Errorf("PRESIDIO_REQUIRED with a URL: %v", err)
	}
}

func TestMalformedInlineKeyIsRefused(t *testing.T) {
	setVault(t)
	t.Setenv("VAULT_KEY", "not-hex")
	if _, err := Load(); err == nil {
		t.Error("a non-hex VAULT_KEY was accepted")
	}
	t.Setenv("VAULT_KEY", "00ff")
	if _, err := Load(); err == nil {
		t.Error("a 2-byte VAULT_KEY was accepted")
	}
}
