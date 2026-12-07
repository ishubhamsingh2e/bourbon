package auth

import (
	"context"
	"time"
)

// CacheStore is a general-purpose TTL key-value port used by rate limiters,
// brute-force counters, role caches, and short-lived OAuth state.
type CacheStore interface {
	Get(ctx context.Context, key string) ([]byte, error)
	Set(ctx context.Context, key string, val []byte, ttl time.Duration) error
	Delete(ctx context.Context, key string) error
	// Increment atomically increments a counter and sets TTL if the key is new.
	Increment(ctx context.Context, key string, ttl time.Duration) (int64, error)
}

// AtomicCacheStore is an optional extension of CacheStore supporting atomic consume-once reads
// (used by OIDC state verification to prevent concurrent replay).
type AtomicCacheStore interface {
	CacheStore
	GetAndDelete(ctx context.Context, key string) ([]byte, error)
}

// SessionRecord represents an active server-side session.
type SessionRecord struct {
	ID          string
	PrincipalID string
	TenantID    string
	Roles       []string
	Permissions []Permission
	AMR         []string
	Client      ClientContext
	Metadata    map[string]any
	CreatedAt   time.Time
	LastSeenAt  time.Time
	ExpiresAt   time.Time
}

// SessionStore manages stateful sessions (typically Redis, SQL, or auth/mem).
type SessionStore interface {
	Create(ctx context.Context, session SessionRecord) error
	Get(ctx context.Context, sessionID string) (SessionRecord, error)
	Touch(ctx context.Context, sessionID string, lastSeen time.Time, newExpiry time.Time) error
	Revoke(ctx context.Context, sessionID string) error
	RevokeAllForPrincipal(ctx context.Context, principalID string) error
}

// RefreshTokenRecord tracks rotated tokens within a single login family.
type RefreshTokenRecord struct {
	TokenHash   string
	FamilyID    string
	PrincipalID string
	TenantID    string
	Roles       []string
	Permissions []Permission
	AMR         []string
	Metadata    map[string]any
	Client      ClientContext
	Used        bool
	Revoked     bool
	ExpiresAt   time.Time
}

// RotationStatus indicates the atomic outcome of TokenFamilyStore.Rotate.
type RotationStatus int

const (
	RotationSuccess RotationStatus = iota
	RotationTokenNotFound
	RotationTokenExpired
	RotationTokenReused // Triggers full family revocation
)

// TokenFamilyStore enforces single-use refresh token rotation and reuse detection.
type TokenFamilyStore interface {
	Create(ctx context.Context, rec RefreshTokenRecord) error
	// Rotate MUST execute atomically (e.g., SQL transaction, Redis Lua script, or mutex).
	Rotate(ctx context.Context, oldHash string, next RefreshTokenRecord) (RotationStatus, RefreshTokenRecord, error)
	RevokeFamily(ctx context.Context, familyID string) error
	RevokeAllForPrincipal(ctx context.Context, principalID string) error
}

// APIKeyRecord represents a stored API key identified by its public Prefix and hashed SecretHash.
type APIKeyRecord struct {
	ID          string
	Prefix      string
	SecretHash  string
	PrincipalID string
	TenantID    string
	Roles       []string
	Permissions []Permission
	Metadata    map[string]any
	ExpiresAt   time.Time
	LastUsedAt  time.Time
	Revoked     bool
}

// APIKeyStore manages API key lookups by public prefix and last-used tracking.
type APIKeyStore interface {
	GetByPrefix(ctx context.Context, prefix string) (APIKeyRecord, error)
	TouchLastUsed(ctx context.Context, id string, usedAt time.Time) error
}

// RoleRepository resolves dynamic custom roles defined at runtime by host tenants.
type RoleRepository interface {
	GetRoles(ctx context.Context, tenantID string, names []string) ([]Role, error)
}

// ExternalIdentity holds verified claims from an external OAuth2/OIDC provider.
type ExternalIdentity struct {
	Provider      string
	Subject       string
	Email         string
	EmailVerified bool
	RawClaims     map[string]any
}

// IdentityMapper bridges external OIDC identities to a host Principal
// without requiring a rigid user table in the framework.
type IdentityMapper interface {
	ResolvePrincipal(ctx context.Context, ext ExternalIdentity) (Principal, error)
}

// SessionHistoryStore tracks known devices/locations for anomaly detection.
type SessionHistoryStore interface {
	GetKnownClients(ctx context.Context, principalID string) ([]ClientContext, error)
	RecordClient(ctx context.Context, principalID string, client ClientContext, seenAt time.Time) error
}

// SecuritySeverity classifies emitted security events.
type SecuritySeverity string

const (
	SeverityInfo     SecuritySeverity = "info"
	SeverityWarn     SecuritySeverity = "warn"
	SeverityCritical SecuritySeverity = "critical"
)

// SecurityEvent represents an observable authentication or security lifecycle event.
type SecurityEvent struct {
	Type        string // e.g., "auth.bruteforce.locked", "auth.token.reused", "auth.anomaly.drift"
	Severity    SecuritySeverity
	PrincipalID string
	TenantID    string
	RequestID   string
	Client      ClientContext
	Details     map[string]any
	OccurredAt  time.Time
}

// EventPublisher emits security events for SIEM logging, alerting, or step-up triggers.
type EventPublisher interface {
	Publish(ctx context.Context, event SecurityEvent)
}
