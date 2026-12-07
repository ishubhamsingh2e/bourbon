// Package defaults provides a zero-configuration NewBundle helper assembling
// AuthManager, RBACAuthorizer, TokenManager, PasswordHasher, built-in providers,
// and security guards using native Go stdlib and in-memory defaults—each overridable via options.
package defaults

import (
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/auth"
	"github.com/ishubhamsingh2e/bourbon/framework/auth/guards/anomaly"
	"github.com/ishubhamsingh2e/bourbon/framework/auth/guards/bruteforce"
	"github.com/ishubhamsingh2e/bourbon/framework/auth/mem"
	"github.com/ishubhamsingh2e/bourbon/framework/auth/providers/apikey"
	"github.com/ishubhamsingh2e/bourbon/framework/auth/providers/jwt"
	"github.com/ishubhamsingh2e/bourbon/framework/auth/providers/session"
)

// Bundle holds a complete, ready-to-use auth stack.
type Bundle struct {
	Manager         *auth.AuthManager
	Authorizer      auth.Authorizer
	TokenManager    auth.TokenManager
	Hasher          auth.PasswordHasher
	JWT             *jwt.Provider
	Session         *session.Provider
	APIKey          *apikey.Provider
	BruteForce      *bruteforce.Guard
	Anomaly         *anomaly.Guard
	Cache           auth.CacheStore
	Sessions        auth.SessionStore
	TokenFamilies   auth.TokenFamilyStore
	APIKeys         auth.APIKeyStore
	SessionHistory  auth.SessionHistoryStore
	Events          auth.EventPublisher
}

// Option customizes any component in Bundle.
type Option func(*Bundle)

// NewBundle constructs a complete auth stack with native stdlib/in-memory defaults.
func NewBundle(opts ...Option) *Bundle {
	b := &Bundle{}
	for _, opt := range opts {
		if opt != nil {
			opt(b)
		}
	}

	if b.Cache == nil {
		b.Cache = mem.NewCacheStore()
	}
	if b.Sessions == nil {
		b.Sessions = mem.NewSessionStore()
	}
	if b.TokenFamilies == nil {
		b.TokenFamilies = mem.NewTokenFamilyStore()
	}
	if b.APIKeys == nil {
		b.APIKeys = mem.NewAPIKeyStore()
	}
	if b.SessionHistory == nil {
		b.SessionHistory = mem.NewSessionHistoryStore()
	}
	if b.Events == nil {
		b.Events = mem.NewEventRecorder()
	}
	if b.Hasher == nil {
		b.Hasher = auth.NewPasswordHasher()
	}
	if b.Authorizer == nil {
		b.Authorizer = auth.NewAuthorizer()
	}
	if b.JWT == nil {
		secret, _ := auth.GenerateSecret(32)
		b.JWT = jwt.NewHMAC(secret)
	}
	if b.Session == nil {
		b.Session = session.New(session.WithStore(b.Sessions))
	}
	if b.APIKey == nil {
		b.APIKey = apikey.New(apikey.WithStore(b.APIKeys))
	}
	if b.BruteForce == nil {
		b.BruteForce = bruteforce.New(
			bruteforce.WithCacheStore(b.Cache),
			bruteforce.WithEventPublisher(b.Events),
		)
	}
	if b.Anomaly == nil {
		b.Anomaly = anomaly.New(
			anomaly.WithHistoryStore(b.SessionHistory),
			anomaly.WithEventPublisher(b.Events),
		)
	}
	if b.TokenManager == nil {
		b.TokenManager = auth.NewTokenManager(
			b.TokenFamilies,
			b.JWT,
			auth.WithTokenEventPublisher(b.Events),
			auth.WithAccessTTL(15*time.Minute),
		)
	}
	if b.Manager == nil {
		b.Manager = auth.NewManager(
			auth.WithProvider(b.JWT),
			auth.WithProvider(b.Session),
			auth.WithProvider(b.APIKey),
			auth.WithGuard(b.BruteForce),
			auth.WithGuard(b.Anomaly),
			auth.WithEventPublisher(b.Events),
		)
	}
	return b
}

// WithJWTSecret configures an HMAC JWT provider with secret.
func WithJWTSecret(secret []byte) Option {
	return func(b *Bundle) {
		b.JWT = jwt.NewHMAC(secret)
	}
}

// WithAuthorizer overrides the Authorizer.
func WithAuthorizer(a auth.Authorizer) Option {
	return func(b *Bundle) { b.Authorizer = a }
}

// WithPasswordHasher overrides the PasswordHasher.
func WithPasswordHasher(h auth.PasswordHasher) Option {
	return func(b *Bundle) { b.Hasher = h }
}

// WithSessionStore overrides the SessionStore.
func WithSessionStore(s auth.SessionStore) Option {
	return func(b *Bundle) { b.Sessions = s }
}

// WithCacheStore overrides the CacheStore.
func WithCacheStore(c auth.CacheStore) Option {
	return func(b *Bundle) { b.Cache = c }
}

// WithTokenFamilyStore overrides the TokenFamilyStore.
func WithTokenFamilyStore(s auth.TokenFamilyStore) Option {
	return func(b *Bundle) { b.TokenFamilies = s }
}

// WithAPIKeyStore overrides the APIKeyStore.
func WithAPIKeyStore(s auth.APIKeyStore) Option {
	return func(b *Bundle) { b.APIKeys = s }
}

// WithEventPublisher overrides the EventPublisher.
func WithEventPublisher(pub auth.EventPublisher) Option {
	return func(b *Bundle) { b.Events = pub }
}
