package auth

import "errors"

var (
	// ErrUnauthenticated is returned when no valid credentials or session are found.
	ErrUnauthenticated = errors.New("auth: unauthenticated")
	// ErrUnauthorized is returned when an authenticated identity lacks required permissions.
	ErrUnauthorized = errors.New("auth: unauthorized")
	// ErrProviderNotFound is returned when no registered AuthProvider supports the credential scheme.
	ErrProviderNotFound = errors.New("auth: provider not found")
	// ErrInvalidCredential is returned when presented credentials are malformed or fail verification.
	ErrInvalidCredential = errors.New("auth: invalid credential")
	// ErrInvalidToken is returned when a token is malformed, unrecognized, or signature-invalid.
	ErrInvalidToken = errors.New("auth: invalid token")
	// ErrTokenExpired is returned when a token or session has passed its expiration time.
	ErrTokenExpired = errors.New("auth: token expired")
	// ErrTokenReused is returned when a rotated refresh token is presented again, triggering family revocation.
	ErrTokenReused = errors.New("auth: refresh token reused")
	// ErrTokenRevoked is returned when a token or session has been explicitly revoked.
	ErrTokenRevoked = errors.New("auth: token revoked")
	// ErrClientMismatch is returned when client binding checks detect subnet or fingerprint drift.
	ErrClientMismatch = errors.New("auth: client context mismatch")
	// ErrLockedOut is returned when a client or identity is temporarily locked out due to brute-force attempts.
	ErrLockedOut = errors.New("auth: locked out")
	// ErrAnomalyDetected is returned when strict anomaly enforcement blocks an unrecognized client context.
	ErrAnomalyDetected = errors.New("auth: anomaly detected")
	// ErrInvalidState is returned when an OAuth2/OIDC state or nonce check fails.
	ErrInvalidState = errors.New("auth: invalid oauth state")
	// ErrAMRRequired is returned when an endpoint requires step-up authentication methods (e.g. MFA).
	ErrAMRRequired = errors.New("auth: required authentication method reference missing")
	// ErrNotFound is returned by outbound store adapters when a requested record does not exist.
	ErrNotFound = errors.New("auth: record not found")
)
