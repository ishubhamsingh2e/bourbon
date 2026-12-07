package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"time"
)

// Clock returns the current time; overrideable for deterministic tests or custom clocks.
type Clock func() time.Time

// DefaultClock returns time.Now().UTC().
func DefaultClock() time.Time {
	return time.Now().UTC()
}

// IDGenerator produces cryptographically random opaque identifiers or tokens.
type IDGenerator func() (string, error)

// DefaultIDGenerator generates 32 random bytes encoded as unpadded base64url.
func DefaultIDGenerator() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// TokenHasher hashes raw secret tokens (sessions, refresh tokens, API key secrets) before storage/lookup.
type TokenHasher func(raw string) string

// DefaultTokenHasher computes the lowercase hex-encoded SHA-256 digest of raw.
func DefaultTokenHasher(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// HTTPDoer abstracts *http.Client for outbound HTTP calls (e.g. OIDC discovery, JWKS, token exchange).
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// DefaultHTTPClient returns a baseline *http.Client with a 10-second timeout.
func DefaultHTTPClient() *http.Client {
	return &http.Client{Timeout: 10 * time.Second}
}
