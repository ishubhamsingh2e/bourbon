// Package apikey provides a prefix + hashed-secret API key AuthProvider
// using constant-time verification and native in-memory defaults.
package apikey

import (
	"context"
	"crypto/subtle"
	"maps"
	"slices"
	"strings"

	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/mem"
	"github.com/ishubhamsingh2e/bourbon/framework/auth"
)

// Option configures Provider.
type Option func(*Provider)

// Provider implements auth.AuthProvider ("apikey") for `<prefix>.<secret>` credentials.
type Provider struct {
	store     auth.APIKeyStore
	separator string
	clock     auth.Clock
	idGen     auth.IDGenerator
	hasher    auth.TokenHasher
}

// New constructs an API key Provider. Omitted store/primitives default to native stdlib/in-memory implementations.
func New(opts ...Option) *Provider {
	p := &Provider{
		separator: ".",
		clock:     auth.DefaultClock,
		idGen:     auth.DefaultIDGenerator,
		hasher:    auth.DefaultTokenHasher,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	if p.store == nil {
		p.store = mem.NewAPIKeyStore()
	}
	return p
}

// WithStore overrides the APIKeyStore (defaults to mem.APIKeyStore).
func WithStore(s auth.APIKeyStore) Option {
	return func(p *Provider) { p.store = s }
}

// WithSeparator overrides the delimiter between prefix and secret (default ".").
func WithSeparator(sep string) Option {
	return func(p *Provider) {
		if sep != "" {
			p.separator = sep
		}
	}
}

// WithClock overrides the clock used for expiry and last-used timestamps.
func WithClock(clk auth.Clock) Option {
	return func(p *Provider) {
		if clk != nil {
			p.clock = clk
		}
	}
}

// WithIDGenerator overrides secret generation in GenerateKey.
func WithIDGenerator(gen auth.IDGenerator) Option {
	return func(p *Provider) {
		if gen != nil {
			p.idGen = gen
		}
	}
}

// WithTokenHasher overrides secret hashing (default SHA-256).
func WithTokenHasher(h auth.TokenHasher) Option {
	return func(p *Provider) {
		if h != nil {
			p.hasher = h
		}
	}
}

func (p *Provider) Name() string                { return "apikey" }
func (p *Provider) Supports(scheme string) bool { return strings.EqualFold(scheme, "apikey") }

// GenerateKey mints a new `<prefix>.<secret>` key and returns the raw key and its SecretHash for storage.
func (p *Provider) GenerateKey(prefix string) (rawKey string, secretHash string, err error) {
	secret, err := p.idGen()
	if err != nil {
		return "", "", err
	}
	return prefix + p.separator + secret, p.hasher(secret), nil
}

// Verify parses `<prefix>.<secret>`, fetches the record by prefix, and compares SecretHash in constant time.
func (p *Provider) Verify(ctx context.Context, cred auth.Credential) (auth.Principal, error) {
	prefix, secret, ok := strings.Cut(cred.Raw, p.separator)
	if !ok || prefix == "" || secret == "" {
		return auth.Principal{}, auth.ErrInvalidCredential
	}

	rec, err := p.store.GetByPrefix(ctx, prefix)
	if err != nil {
		return auth.Principal{}, auth.ErrInvalidCredential
	}
	if rec.Revoked {
		return auth.Principal{}, auth.ErrTokenRevoked
	}
	now := p.clock()
	if !rec.ExpiresAt.IsZero() && now.After(rec.ExpiresAt) {
		return auth.Principal{}, auth.ErrTokenExpired
	}

	actualHash := p.hasher(secret)
	if subtle.ConstantTimeCompare([]byte(actualHash), []byte(rec.SecretHash)) != 1 {
		return auth.Principal{}, auth.ErrInvalidCredential
	}

	_ = p.store.TouchLastUsed(ctx, rec.ID, now)

	return auth.Principal{
		ID:          rec.PrincipalID,
		TenantID:    rec.TenantID,
		Roles:       slices.Clone(rec.Roles),
		Permissions: slices.Clone(rec.Permissions),
		AuthMethod:  "apikey",
		Metadata:    maps.Clone(rec.Metadata),
	}, nil
}

var _ auth.AuthProvider = (*Provider)(nil)
