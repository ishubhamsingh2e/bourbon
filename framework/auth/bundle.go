package auth

import (
	"crypto/rand"
)

// GenerateSecret returns n cryptographically random bytes (useful for default HMAC secrets).
func GenerateSecret(n int) ([]byte, error) {
	if n <= 0 {
		n = 32
	}
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return b, nil
}
