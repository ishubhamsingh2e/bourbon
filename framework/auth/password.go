package auth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"strings"
)

// PasswordHasher defines password hashing and verification contracts.
type PasswordHasher interface {
	Hash(plain string) (string, error)
	Verify(plain, hash string) (bool, error)
}

// ReferencePasswordHasher provides a zero-dependency PBKDF2-SHA256 password hasher
// with backward-compatible verification for legacy v1$ salted SHA-256 digests.
type ReferencePasswordHasher struct {
	iterations int
	keyLen     int
}

// NewPasswordHasher creates a new reference password hasher (100,000 PBKDF2-SHA256 iterations).
func NewPasswordHasher(iterations ...int) *ReferencePasswordHasher {
	iter := 100_000
	if len(iterations) > 0 && iterations[0] > 0 {
		iter = iterations[0]
	}
	return &ReferencePasswordHasher{
		iterations: iter,
		keyLen:     32,
	}
}

// Hash generates a salted PBKDF2-SHA256 cryptographic digest for plain.
func (h *ReferencePasswordHasher) Hash(plain string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("auth: failed generating salt: %w", err)
	}

	digest, err := pbkdf2.Key(sha256.New, plain, salt, h.iterations, h.keyLen)
	if err != nil {
		return "", fmt.Errorf("auth: pbkdf2 failed: %w", err)
	}
	return fmt.Sprintf("v2$%d$%s$%s", h.iterations, hex.EncodeToString(salt), hex.EncodeToString(digest)), nil
}

// Verify checks whether plain matches hash in constant time (supports v2$ PBKDF2 and legacy v1$).
func (h *ReferencePasswordHasher) Verify(plain, hash string) (bool, error) {
	parts := strings.Split(hash, "$")
	switch {
	case len(parts) == 4 && parts[0] == "v2":
		var iter int
		if _, err := fmt.Sscanf(parts[1], "%d", &iter); err != nil || iter <= 0 {
			return false, fmt.Errorf("auth: invalid pbkdf2 iteration count")
		}
		salt, err := hex.DecodeString(parts[2])
		if err != nil {
			return false, fmt.Errorf("auth: invalid salt encoding: %w", err)
		}
		expectedDigest, err := hex.DecodeString(parts[3])
		if err != nil {
			return false, fmt.Errorf("auth: invalid digest encoding: %w", err)
		}
		actualDigest, err := pbkdf2.Key(sha256.New, plain, salt, iter, len(expectedDigest))
		if err != nil {
			return false, fmt.Errorf("auth: pbkdf2 verify failed: %w", err)
		}
		return subtle.ConstantTimeCompare(actualDigest, expectedDigest) == 1, nil

	case len(parts) == 3 && parts[0] == "v1":
		salt, err := hex.DecodeString(parts[1])
		if err != nil {
			return false, fmt.Errorf("auth: invalid salt encoding: %w", err)
		}
		expectedDigest, err := hex.DecodeString(parts[2])
		if err != nil {
			return false, fmt.Errorf("auth: invalid digest encoding: %w", err)
		}
		actualDigest := computeLegacyV1Digest(plain, salt, 10000)
		return subtle.ConstantTimeCompare(actualDigest, expectedDigest) == 1, nil

	default:
		return false, fmt.Errorf("auth: invalid password hash format")
	}
}

func computeLegacyV1Digest(plain string, salt []byte, iterations int) []byte {
	hasher := sha256.New()
	hasher.Write(salt)
	hasher.Write([]byte(plain))
	digest := hasher.Sum(nil)

	for i := 1; i < iterations; i++ {
		hasher.Reset()
		hasher.Write(digest)
		digest = hasher.Sum(nil)
	}
	return digest
}
