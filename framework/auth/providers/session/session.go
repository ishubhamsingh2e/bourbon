// Package session provides a stateful opaque-token session AuthProvider
// with SHA-256 token hashing, sliding TTL renewal, and native in-memory defaults.
package session

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/auth"
	"github.com/ishubhamsingh2e/bourbon/framework/auth/mem"
)

// Option configures Provider.
type Option func(*Provider)

// Provider implements auth.AuthProvider ("session") over an auth.SessionStore.
type Provider struct {
	store          auth.SessionStore
	ttl            time.Duration
	touchThreshold time.Duration
	clock          auth.Clock
	idGen          auth.IDGenerator
	hasher         auth.TokenHasher
}

// New constructs a session Provider. Omitted store/primitives default to native stdlib/in-memory implementations.
func New(opts ...Option) *Provider {
	p := &Provider{
		ttl:            24 * time.Hour,
		touchThreshold: 12 * time.Hour,
		clock:          auth.DefaultClock,
		idGen:          auth.DefaultIDGenerator,
		hasher:         auth.DefaultTokenHasher,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	if p.store == nil {
		p.store = mem.NewSessionStore(p.clock)
	}
	return p
}

// WithStore overrides the SessionStore (defaults to mem.SessionStore).
func WithStore(s auth.SessionStore) Option {
	return func(p *Provider) { p.store = s }
}

// WithTTL sets the default session lifetime (default 24h).
func WithTTL(d time.Duration) Option {
	return func(p *Provider) {
		if d > 0 {
			p.ttl = d
		}
	}
}

// WithTouchThreshold sets the remaining-TTL threshold below which Verify extends the session.
func WithTouchThreshold(d time.Duration) Option {
	return func(p *Provider) { p.touchThreshold = d }
}

// WithClock overrides the clock used for expiry and sliding TTL calculations.
func WithClock(clk auth.Clock) Option {
	return func(p *Provider) {
		if clk != nil {
			p.clock = clk
		}
	}
}

// WithIDGenerator overrides opaque session token generation.
func WithIDGenerator(gen auth.IDGenerator) Option {
	return func(p *Provider) {
		if gen != nil {
			p.idGen = gen
		}
	}
}

// WithTokenHasher overrides token hashing before storage/lookup (default SHA-256).
func WithTokenHasher(h auth.TokenHasher) Option {
	return func(p *Provider) {
		if h != nil {
			p.hasher = h
		}
	}
}

func (p *Provider) Name() string               { return "session" }
func (p *Provider) Supports(scheme string) bool { return strings.EqualFold(scheme, "session") }

// Create issues a new opaque session token, persists its hashed SessionRecord, and returns the raw token.
func (p *Provider) Create(ctx context.Context, principal auth.Principal, client auth.ClientContext, ttl ...time.Duration) (string, auth.SessionRecord, error) {
	dur := p.ttl
	if len(ttl) > 0 && ttl[0] > 0 {
		dur = ttl[0]
	}
	rawToken, err := p.idGen()
	if err != nil {
		return "", auth.SessionRecord{}, err
	}
	now := p.clock()
	rec := auth.SessionRecord{
		ID:          p.hasher(rawToken),
		PrincipalID: principal.ID,
		TenantID:    principal.TenantID,
		Roles:       slices.Clone(principal.Roles),
		Permissions: slices.Clone(principal.Permissions),
		AMR:         slices.Clone(principal.AMR),
		Client:      client,
		Metadata:    maps.Clone(principal.Metadata),
		CreatedAt:   now,
		LastSeenAt:  now,
		ExpiresAt:   now.Add(dur),
	}
	if err := p.store.Create(ctx, rec); err != nil {
		return "", auth.SessionRecord{}, err
	}
	return rawToken, rec, nil
}

// Verify validates the raw session token, slides TTL if below threshold, and returns Principal.
func (p *Provider) Verify(ctx context.Context, cred auth.Credential) (auth.Principal, error) {
	if cred.Raw == "" {
		return auth.Principal{}, auth.ErrUnauthenticated
	}

	hashedID := p.hasher(cred.Raw)
	rec, err := p.store.Get(ctx, hashedID)
	if err != nil {
		if errors.Is(err, auth.ErrTokenExpired) {
			return auth.Principal{}, auth.ErrTokenExpired
		}
		return auth.Principal{}, auth.ErrUnauthenticated
	}

	now := p.clock()
	if !rec.ExpiresAt.IsZero() && now.After(rec.ExpiresAt) {
		_ = p.store.Revoke(ctx, hashedID)
		return auth.Principal{}, auth.ErrTokenExpired
	}

	if !rec.ExpiresAt.IsZero() && (p.touchThreshold <= 0 || rec.ExpiresAt.Sub(now) <= p.touchThreshold) {
		_ = p.store.Touch(ctx, hashedID, now, now.Add(p.ttl))
	}

	return auth.Principal{
		ID:          rec.PrincipalID,
		TenantID:    rec.TenantID,
		Roles:       slices.Clone(rec.Roles),
		Permissions: slices.Clone(rec.Permissions),
		SessionID:   rec.ID,
		AuthMethod:  "session",
		AMR:         slices.Clone(rec.AMR),
		Metadata:    maps.Clone(rec.Metadata),
	}, nil
}

// Revoke deletes the session identified by rawToken.
func (p *Provider) Revoke(ctx context.Context, rawToken string) error {
	if rawToken == "" {
		return nil
	}
	return p.store.Revoke(ctx, p.hasher(rawToken))
}

// RevokeAll revokes every active session for principalID.
func (p *Provider) RevokeAll(ctx context.Context, principalID string) error {
	return p.store.RevokeAllForPrincipal(ctx, principalID)
}

var _ auth.AuthProvider = (*Provider)(nil)
