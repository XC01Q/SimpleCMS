package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

const (
	vaultPrefix = "v1:"
	hkdfSalt    = "simplecms-vault-v1-salt"
	hkdfInfo    = "simplecms-aes-256-gcm-secret-key"
)

var (
	// ErrVaultDisabled indicates SIMPLECMS_SECRET is unset or too short.
	ErrVaultDisabled = errors.New("SIMPLECMS_SECRET is not configured")
	// ErrDecryptFailed indicates ciphertext authentication or format failed.
	ErrDecryptFailed = errors.New("unable to decrypt secret with current SIMPLECMS_SECRET")
)

// Vault encrypts and decrypts stored secrets (Cloudflare API token, Turnstile secret)
// using AES-256-GCM with an HKDF-SHA256 key derived from SIMPLECMS_SECRET.
type Vault struct {
	aead    cipher.AEAD
	enabled bool
}

// NewVault creates a Vault from rawSecret (SIMPLECMS_SECRET). If rawSecret is empty,
// the vault is marked disabled and Encrypt/Decrypt return ErrVaultDisabled.
func NewVault(rawSecret string) (*Vault, error) {
	rawSecret = strings.TrimSpace(rawSecret)
	if rawSecret == "" {
		return &Vault{enabled: false}, nil
	}
	if len(rawSecret) < 16 {
		return nil, fmt.Errorf("%w: must be at least 16 characters", ErrVaultDisabled)
	}

	key, err := hkdf.Key(sha256.New, []byte(rawSecret), []byte(hkdfSalt), hkdfInfo, 32)
	if err != nil {
		return nil, fmt.Errorf("derive vault key: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create AES cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create GCM AEAD: %w", err)
	}

	return &Vault{
		aead:    aead,
		enabled: true,
	}, nil
}

// Enabled reports whether SIMPLECMS_SECRET is configured and encryption is available.
func (v *Vault) Enabled() bool {
	return v != nil && v.enabled && v.aead != nil
}

// Encrypt encrypts plaintext into an authenticated "v1:<base64>" blob.
func (v *Vault) Encrypt(plaintext string) (string, error) {
	if !v.Enabled() {
		return "", ErrVaultDisabled
	}
	nonce := make([]byte, v.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	sealed := v.aead.Seal(nonce, nonce, []byte(plaintext), []byte(vaultPrefix))
	return vaultPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt authenticates and decrypts a "v1:<base64>" blob back to plaintext.
func (v *Vault) Decrypt(encoded string) (string, error) {
	if !v.Enabled() {
		return "", ErrVaultDisabled
	}
	if !strings.HasPrefix(encoded, vaultPrefix) {
		return "", ErrDecryptFailed
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(encoded, vaultPrefix))
	if err != nil {
		return "", ErrDecryptFailed
	}
	nonceSize := v.aead.NonceSize()
	if len(raw) < nonceSize {
		return "", ErrDecryptFailed
	}
	nonce, ciphertext := raw[:nonceSize], raw[nonceSize:]
	plain, err := v.aead.Open(nil, nonce, ciphertext, []byte(vaultPrefix))
	if err != nil {
		return "", ErrDecryptFailed
	}
	return string(plain), nil
}

// MaskTail returns a safe display suffix showing only the last 4 characters.
func MaskTail(secret string) string {
	s := strings.TrimSpace(secret)
	if len(s) <= 4 {
		return "****"
	}
	return "••••" + s[len(s)-4:]
}
