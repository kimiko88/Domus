// Package config provides AES-256-GCM encryption/decryption for sensitive
// secrets (backup archives).
//
// Wire format v2 (current, written by Encrypt):
//
//	[ magic "DMB2" (4) | salt (16) | nonce (12) | ciphertext+tag ]
//
// Key derivation: Argon2id with OWASP-recommended parameters
// (m=46 MiB, t=1, p=1 is one OWASP profile; Domus uses the stronger
// m=64 MiB, t=3, p=4 profile also used for password hashing) → 32-byte
// AES-256 key. The header is bound as GCM additional data.
//
// Wire format v1 (legacy, decrypt-only):
//
//	[ salt (16) | nonce (12) | ciphertext+tag ]
//
// with PBKDF2-SHA256 at 100_000 iterations (below the OWASP 600_000 floor,
// SEC-21). Old archives remain restorable; new archives are always v2.
package config

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"io"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/pbkdf2"
)

const (
	saltLen  = 16
	nonceLen = 12
	keyLen   = 32 // AES-256

	// MinPassphraseLength is the minimum accepted backup passphrase
	// length for new encryptions (SEC-17/SEC-21). Decryption of legacy
	// archives with shorter passphrases remains possible.
	MinPassphraseLength = 12

	// Argon2id parameters for backup key derivation (OWASP profile or
	// stronger: m=64 MiB, t=3, p=4).
	argonTime    = 3
	argonMemory  = 64 * 1024 // KiB
	argonThreads = 4

	// legacyPBKDF2Iterations is the v1 iteration count, kept only so
	// pre-existing archives can still be decrypted.
	legacyPBKDF2Iterations = 100_000
)

var magicV2 = []byte("DMB2")

// DeriveKey derives a 32-byte AES key from passphrase + salt using
// Argon2id (the v2 KDF). The salt must be exactly saltLen bytes.
func DeriveKey(passphrase string, salt []byte) ([]byte, error) {
	if len(salt) != saltLen {
		return nil, fmt.Errorf("secrets: salt must be %d bytes, got %d", saltLen, len(salt))
	}
	return argon2.IDKey([]byte(passphrase), salt, argonTime, argonMemory, argonThreads, keyLen), nil
}

func deriveKeyLegacy(passphrase string, salt []byte) []byte {
	return pbkdf2.Key([]byte(passphrase), salt, legacyPBKDF2Iterations, keyLen, sha256.New)
}

// ValidatePassphrase enforces the policy for new backup encryptions.
func ValidatePassphrase(passphrase string) error {
	if utf8.RuneCountInString(passphrase) < MinPassphraseLength {
		return fmt.Errorf("secrets: passphrase must be at least %d characters", MinPassphraseLength)
	}
	return nil
}

// Encrypt encrypts plaintext using AES-256-GCM with a freshly generated
// random salt and nonce, deriving the key with Argon2id (format v2).
func Encrypt(plaintext []byte, passphrase string) ([]byte, error) {
	if err := ValidatePassphrase(passphrase); err != nil {
		return nil, err
	}
	salt := make([]byte, saltLen)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, fmt.Errorf("secrets: failed to generate salt: %w", err)
	}
	key, err := DeriveKey(passphrase, salt)
	if err != nil {
		return nil, err
	}
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, nonceLen)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("secrets: failed to generate nonce: %w", err)
	}
	header := make([]byte, 0, len(magicV2)+saltLen+nonceLen)
	header = append(header, magicV2...)
	header = append(header, salt...)
	header = append(header, nonce...)
	ciphertext := gcm.Seal(nil, nonce, plaintext, header)
	return append(header, ciphertext...), nil
}

// Decrypt decrypts a v2 (Argon2id) or legacy v1 (PBKDF2) blob produced by
// Encrypt. It returns an error if the blob is malformed, the passphrase is
// wrong, or the authentication tag does not match.
func Decrypt(blob []byte, passphrase string) ([]byte, error) {
	if bytes.HasPrefix(blob, magicV2) {
		headerLen := len(magicV2) + saltLen + nonceLen
		if len(blob) < headerLen+1 {
			return nil, fmt.Errorf("secrets: ciphertext too short (%d bytes)", len(blob))
		}
		salt := blob[len(magicV2) : len(magicV2)+saltLen]
		nonce := blob[len(magicV2)+saltLen : headerLen]
		key, err := DeriveKey(passphrase, salt)
		if err != nil {
			return nil, err
		}
		gcm, err := newGCM(key)
		if err != nil {
			return nil, err
		}
		plaintext, err := gcm.Open(nil, nonce, blob[headerLen:], blob[:headerLen])
		if err != nil {
			return nil, fmt.Errorf("secrets: decryption failed (wrong passphrase or tampered data): %w", err)
		}
		return plaintext, nil
	}
	// Legacy v1: salt | nonce | ciphertext, PBKDF2-SHA256 100k.
	if len(blob) < saltLen+nonceLen+1 {
		return nil, fmt.Errorf("secrets: ciphertext too short (%d bytes)", len(blob))
	}
	salt := blob[:saltLen]
	nonce := blob[saltLen : saltLen+nonceLen]
	gcm, err := newGCM(deriveKeyLegacy(passphrase, salt))
	if err != nil {
		return nil, err
	}
	plaintext, err := gcm.Open(nil, nonce, blob[saltLen+nonceLen:], nil)
	if err != nil {
		return nil, fmt.Errorf("secrets: decryption failed (wrong passphrase or tampered data): %w", err)
	}
	return plaintext, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("secrets: failed to create AES cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("secrets: failed to create GCM: %w", err)
	}
	return gcm, nil
}
