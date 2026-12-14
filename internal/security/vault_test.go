package security_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/security"
)

func TestVaultEncryptDecryptAndWrongSecret(t *testing.T) {
	v1, err := security.NewVault("super-secret-master-key-0123456789")
	if err != nil {
		t.Fatalf("NewVault: %v", err)
	}
	if !v1.Enabled() {
		t.Fatal("expected vault enabled")
	}

	token := "cf_live_api_token_sensitive_value_9999"
	enc, err := v1.Encrypt(token)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if strings.Contains(enc, token) || !strings.HasPrefix(enc, "v1:") {
		t.Fatalf("ciphertext must not contain plaintext and must carry v1 prefix: %q", enc)
	}

	dec, err := v1.Decrypt(enc)
	if err != nil || dec != token {
		t.Fatalf("Decrypt failed: got %q err=%v", dec, err)
	}

	// Decrypting with a different SIMPLECMS_SECRET must fail
	v2, err := security.NewVault("completely-different-secret-key-9876")
	if err != nil {
		t.Fatalf("NewVault v2: %v", err)
	}
	if _, err := v2.Decrypt(enc); !errors.Is(err, security.ErrDecryptFailed) {
		t.Fatalf("expected ErrDecryptFailed with different secret, got %v", err)
	}

	// Disabled vault when SIMPLECMS_SECRET is empty
	vDisabled, err := security.NewVault("")
	if err != nil {
		t.Fatalf("NewVault empty: %v", err)
	}
	if vDisabled.Enabled() {
		t.Fatal("expected disabled vault")
	}
	if _, err := vDisabled.Encrypt(token); !errors.Is(err, security.ErrVaultDisabled) {
		t.Fatalf("expected ErrVaultDisabled, got %v", err)
	}
}

func TestVaultDBStorageNotPlaintext(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	vault, err := security.NewVault("master-secret-key-for-sqlite-test")
	if err != nil {
		t.Fatalf("NewVault: %v", err)
	}

	secretVal := "cf_secret_token_abcdef"
	enc, err := vault.Encrypt(secretVal)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	settings := sqlite.NewSettingsRepo(db)
	if err := settings.Set(ctx, "cf_api_token_enc", enc); err != nil {
		t.Fatalf("Set: %v", err)
	}

	stored, err := settings.Get(ctx, "cf_api_token_enc")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if stored == secretVal || strings.Contains(stored, secretVal) {
		t.Fatal("token stored in plaintext in SQLite!")
	}

	// Verify audit_log table works
	audit := sqlite.NewAuditRepo(db)
	if err := audit.Record(ctx, &domain.AuditEntry{
		Actor:  "sysop",
		Action: "cf_token_save",
		Target: "cloudflare",
		Status: "ok",
		Detail: "saved token ****cdef",
	}); err != nil {
		t.Fatalf("AuditRepo.Record: %v", err)
	}
	entries, err := audit.ListRecent(ctx, 10)
	if err != nil || len(entries) != 1 || entries[0].Action != "cf_token_save" {
		t.Fatalf("unexpected audit entries: %+v err=%v", entries, err)
	}

	// Edge cases: short master secret (<16 chars), malformed decrypt payloads, disabled decrypt, MaskTail.
	if _, err := security.NewVault("too-short"); !errors.Is(err, security.ErrVaultDisabled) {
		t.Fatalf("expected ErrVaultDisabled on short secret, got %v", err)
	}
	vDis, _ := security.NewVault("")
	if _, err := vDis.Decrypt("v1:abcd"); !errors.Is(err, security.ErrVaultDisabled) {
		t.Fatalf("expected ErrVaultDisabled on disabled decrypt, got %v", err)
	}
	for _, badCipher := range []string{"badprefix", "v1:not-valid-b64!", "v1:AAAA"} {
		if _, err := vault.Decrypt(badCipher); !errors.Is(err, security.ErrDecryptFailed) {
			t.Fatalf("expected ErrDecryptFailed on %q, got %v", badCipher, err)
		}
	}
	if got := security.MaskTail("ab"); got != "****" {
		t.Fatalf("expected MaskTail short mask ****, got %q", got)
	}
	if got := security.MaskTail("cf_secret_1234"); !strings.HasSuffix(got, "1234") {
		t.Fatalf("expected MaskTail tail 1234, got %q", got)
	}
}
