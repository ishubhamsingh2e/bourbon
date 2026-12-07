package auth

import (
	"context"
	"maps"
	"slices"
	"time"
)

// TokenPair represents an issued access + refresh token bundle.
type TokenPair struct {
	AccessToken  string
	RefreshToken string
	FamilyID     string
	ExpiresIn    time.Duration
}

// AccessTokenIssuer signs stateless access tokens for a Principal (e.g. providers/jwt).
type AccessTokenIssuer interface {
	IssueAccessToken(ctx context.Context, p Principal, ttl time.Duration) (string, error)
}

// PrincipalLoader optionally reloads fresh Principal attributes (roles/status) during Refresh.
type PrincipalLoader func(ctx context.Context, principalID, tenantID string) (Principal, error)

// BindingPolicy controls how TokenManager handles ClientContext drift on Refresh.
type BindingPolicy int

const (
	// BindWarn emits a SeverityWarn SecurityEvent on subnet/fingerprint drift without rejecting.
	BindWarn BindingPolicy = 0
	// BindRejectSubnet rejects Refresh with ErrClientMismatch when Subnet drifts.
	BindRejectSubnet BindingPolicy = 1 << iota
	// BindRejectFingerprint rejects Refresh with ErrClientMismatch when Fingerprint drifts.
	BindRejectFingerprint
	// BindRevokeOnMismatch also revokes the token family when a binding rejection occurs.
	BindRevokeOnMismatch
)

// TokenManager handles token issuance, refresh rotation, and hijack binding checks.
type TokenManager interface {
	Issue(ctx context.Context, p Principal, client ClientContext) (TokenPair, error)
	Refresh(ctx context.Context, rawRefreshToken string, client ClientContext) (TokenPair, Principal, error)
	RevokeFamily(ctx context.Context, familyID string) error
}

// TokenManagerOption configures DefaultTokenManager.
type TokenManagerOption func(*DefaultTokenManager)

// DefaultTokenManager implements TokenManager with SHA-256 token hashing,
// atomic family rotation, reuse revocation, and configurable client binding checks.
type DefaultTokenManager struct {
	store           TokenFamilyStore
	issuer          AccessTokenIssuer
	events          EventPublisher
	accessTTL       time.Duration
	refreshTTL      time.Duration
	bindingPolicy   BindingPolicy
	clock           Clock
	idGen           IDGenerator
	hasher          TokenHasher
	principalLoader PrincipalLoader
}

// NewTokenManager constructs a DefaultTokenManager.
// If store is nil, callers must pass a TokenFamilyStore or use auth/mem.NewTokenFamilyStore().
func NewTokenManager(store TokenFamilyStore, issuer AccessTokenIssuer, opts ...TokenManagerOption) *DefaultTokenManager {
	tm := &DefaultTokenManager{
		store:         store,
		issuer:        issuer,
		accessTTL:     15 * time.Minute,
		refreshTTL:    7 * 24 * time.Hour,
		bindingPolicy: BindWarn,
		clock:         DefaultClock,
		idGen:         DefaultIDGenerator,
		hasher:        DefaultTokenHasher,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(tm)
		}
	}
	return tm
}

// WithAccessTTL sets the access token lifetime (default 15m).
func WithAccessTTL(d time.Duration) TokenManagerOption {
	return func(tm *DefaultTokenManager) {
		if d > 0 {
			tm.accessTTL = d
		}
	}
}

// WithRefreshTTL sets the refresh token lifetime (default 7d).
func WithRefreshTTL(d time.Duration) TokenManagerOption {
	return func(tm *DefaultTokenManager) {
		if d > 0 {
			tm.refreshTTL = d
		}
	}
}

// WithBindingPolicy configures client binding enforcement on Refresh.
func WithBindingPolicy(policy BindingPolicy) TokenManagerOption {
	return func(tm *DefaultTokenManager) {
		tm.bindingPolicy = policy
	}
}

// WithTokenEventPublisher attaches an EventPublisher for reuse and drift events.
func WithTokenEventPublisher(pub EventPublisher) TokenManagerOption {
	return func(tm *DefaultTokenManager) {
		tm.events = pub
	}
}

// WithTokenClock overrides the clock used by DefaultTokenManager.
func WithTokenClock(clk Clock) TokenManagerOption {
	return func(tm *DefaultTokenManager) {
		if clk != nil {
			tm.clock = clk
		}
	}
}

// WithTokenIDGenerator overrides the CSPRNG token/family ID generator.
func WithTokenIDGenerator(gen IDGenerator) TokenManagerOption {
	return func(tm *DefaultTokenManager) {
		if gen != nil {
			tm.idGen = gen
		}
	}
}

// WithTokenHasher overrides the refresh token hashing function (default SHA-256).
func WithTokenHasher(h TokenHasher) TokenManagerOption {
	return func(tm *DefaultTokenManager) {
		if h != nil {
			tm.hasher = h
		}
	}
}

// WithPrincipalLoader reloads fresh Principal claims/roles on Refresh.
func WithPrincipalLoader(loader PrincipalLoader) TokenManagerOption {
	return func(tm *DefaultTokenManager) {
		tm.principalLoader = loader
	}
}

// Issue mints a new AccessToken + RefreshToken pair and starts a new refresh token family.
func (tm *DefaultTokenManager) Issue(ctx context.Context, p Principal, client ClientContext) (TokenPair, error) {
	if tm.store == nil || tm.issuer == nil {
		return TokenPair{}, ErrInvalidToken
	}

	familyID, err := tm.idGen()
	if err != nil {
		return TokenPair{}, err
	}
	rawRefresh, err := tm.idGen()
	if err != nil {
		return TokenPair{}, err
	}

	accessToken, err := tm.issuer.IssueAccessToken(ctx, p, tm.accessTTL)
	if err != nil {
		return TokenPair{}, err
	}

	rec := RefreshTokenRecord{
		TokenHash:   tm.hasher(rawRefresh),
		FamilyID:    familyID,
		PrincipalID: p.ID,
		TenantID:    p.TenantID,
		Roles:       slices.Clone(p.Roles),
		Permissions: slices.Clone(p.Permissions),
		AMR:         slices.Clone(p.AMR),
		Metadata:    maps.Clone(p.Metadata),
		Client:      client,
		ExpiresAt:   tm.clock().Add(tm.refreshTTL),
	}
	if err := tm.store.Create(ctx, rec); err != nil {
		return TokenPair{}, err
	}

	return TokenPair{
		AccessToken:  accessToken,
		RefreshToken: rawRefresh,
		FamilyID:     familyID,
		ExpiresIn:    tm.accessTTL,
	}, nil
}

// Refresh atomically rotates rawRefreshToken, revoking the family on reuse and checking client binding.
func (tm *DefaultTokenManager) Refresh(ctx context.Context, rawRefreshToken string, client ClientContext) (TokenPair, Principal, error) {
	if tm.store == nil || tm.issuer == nil || rawRefreshToken == "" {
		return TokenPair{}, Principal{}, ErrInvalidToken
	}

	nextRaw, err := tm.idGen()
	if err != nil {
		return TokenPair{}, Principal{}, err
	}

	oldHash := tm.hasher(rawRefreshToken)
	nextRec := RefreshTokenRecord{
		TokenHash: tm.hasher(nextRaw),
		Client:    client,
		ExpiresAt: tm.clock().Add(tm.refreshTTL),
	}

	status, oldRec, err := tm.store.Rotate(ctx, oldHash, nextRec)
	if err != nil {
		return TokenPair{}, Principal{}, err
	}

	switch status {
	case RotationTokenNotFound:
		return TokenPair{}, Principal{}, ErrInvalidToken
	case RotationTokenExpired:
		return TokenPair{}, Principal{}, ErrTokenExpired
	case RotationTokenReused:
		_ = tm.store.RevokeFamily(ctx, oldRec.FamilyID)
		if tm.events != nil {
			tm.events.Publish(ctx, SecurityEvent{
				Type:        "auth.token.reused",
				Severity:    SeverityCritical,
				PrincipalID: oldRec.PrincipalID,
				TenantID:    oldRec.TenantID,
				Client:      client,
				Details:     map[string]any{"family_id": oldRec.FamilyID},
				OccurredAt:  tm.clock(),
			})
		}
		return TokenPair{}, Principal{}, ErrTokenReused
	}

	// Copy principal attributes forward onto the newly rotated record if store didn't populate them.
	subnetDrift := oldRec.Client.Subnet != "" && client.Subnet != "" && oldRec.Client.Subnet != client.Subnet
	fpDrift := oldRec.Client.Fingerprint != "" && client.Fingerprint != "" && oldRec.Client.Fingerprint != client.Fingerprint
	if subnetDrift || fpDrift {
		if tm.events != nil {
			tm.events.Publish(ctx, SecurityEvent{
				Type:        "auth.token.binding_mismatch",
				Severity:    SeverityWarn,
				PrincipalID: oldRec.PrincipalID,
				TenantID:    oldRec.TenantID,
				Client:      client,
				Details: map[string]any{
					"family_id":         oldRec.FamilyID,
					"subnet_drift":      subnetDrift,
					"fingerprint_drift": fpDrift,
				},
				OccurredAt: tm.clock(),
			})
		}
		reject := (subnetDrift && tm.bindingPolicy&BindRejectSubnet != 0) ||
			(fpDrift && tm.bindingPolicy&BindRejectFingerprint != 0)
		if reject {
			if tm.bindingPolicy&BindRevokeOnMismatch != 0 {
				_ = tm.store.RevokeFamily(ctx, oldRec.FamilyID)
			}
			return TokenPair{}, Principal{}, ErrClientMismatch
		}
	}

	p := Principal{
		ID:          oldRec.PrincipalID,
		TenantID:    oldRec.TenantID,
		Roles:       slices.Clone(oldRec.Roles),
		Permissions: slices.Clone(oldRec.Permissions),
		AuthMethod:  "refresh",
		AMR:         slices.Clone(oldRec.AMR),
		Metadata:    maps.Clone(oldRec.Metadata),
	}
	if tm.principalLoader != nil {
		loaded, loadErr := tm.principalLoader(ctx, oldRec.PrincipalID, oldRec.TenantID)
		if loadErr != nil {
			return TokenPair{}, Principal{}, loadErr
		}
		p = loaded
	}

	accessToken, err := tm.issuer.IssueAccessToken(ctx, p, tm.accessTTL)
	if err != nil {
		return TokenPair{}, Principal{}, err
	}

	return TokenPair{
		AccessToken:  accessToken,
		RefreshToken: nextRaw,
		FamilyID:     oldRec.FamilyID,
		ExpiresIn:    tm.accessTTL,
	}, p, nil
}

// RevokeFamily revokes all refresh tokens belonging to familyID.
func (tm *DefaultTokenManager) RevokeFamily(ctx context.Context, familyID string) error {
	if tm.store == nil {
		return nil
	}
	return tm.store.RevokeFamily(ctx, familyID)
}

var _ TokenManager = (*DefaultTokenManager)(nil)
