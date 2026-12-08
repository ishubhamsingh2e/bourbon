// Package jwt provides a JWT AuthProvider and AccessTokenIssuer adapter wrapping framework/auth/providers/jwt.
package jwt

import (
	"github.com/ishubhamsingh2e/bourbon/framework/auth"
	stdjwt "github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/providers/jwt"
)

// TokenProvider wraps framework/auth/providers/jwt.Provider for Bourbon adapter consumers.
type TokenProvider = stdjwt.Provider

// NewTokenProvider constructs an HMAC-SHA256 JWT TokenProvider with the given signing secret.
func NewTokenProvider(secret []byte, opts ...stdjwt.Option) *TokenProvider {
	return stdjwt.NewHMAC(secret, opts...)
}

// New constructs a JWT TokenProvider with custom algorithm, keys, and validation options.
func New(opts ...stdjwt.Option) *TokenProvider {
	return stdjwt.New(opts...)
}

var (
	_ auth.AuthProvider      = (*TokenProvider)(nil)
	_ auth.AccessTokenIssuer = (*TokenProvider)(nil)
)
