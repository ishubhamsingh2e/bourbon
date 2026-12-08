// Package defaults provides a zero-configuration NewBundle helper assembling
// AuthManager, RBACAuthorizer, TokenManager, PasswordHasher, built-in providers,
// and security guards using native Go stdlib and in-memory defaults—each overridable via options.
package defaults

import (
	"errors"
	"strings"
	"time"

	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/guards/anomaly"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/guards/bruteforce"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/mem"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/providers/apikey"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/providers/jwt"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/providers/session"
	"github.com/ishubhamsingh2e/bourbon/framework/auth"
)

// Bundle holds a complete, ready-to-use auth stack.
type Bundle struct {
	Manager        *auth.AuthManager
	Authorizer     auth.Authorizer
	TokenManager   auth.TokenManager
	Hasher         auth.PasswordHasher
	JWT            *jwt.Provider
	Session        *session.Provider
	APIKey         *apikey.Provider
	BruteForce     *bruteforce.Guard
	Anomaly        *anomaly.Guard
	Cache          auth.CacheStore
	Sessions       auth.SessionStore
	TokenFamilies  auth.TokenFamilyStore
	APIKeys        auth.APIKeyStore
	SessionHistory auth.SessionHistoryStore
	Events         auth.EventPublisher

	environment        string
	ephemeralDevSecret bool
}

// Option customizes any component in Bundle.
type Option func(*Bundle)

// WithEnvironment sets the runtime environment name ("dev", "test", "production", etc.).
func WithEnvironment(env string) Option {
	return func(b *Bundle) {
		b.environment = strings.ToLower(strings.TrimSpace(env))
	}
}

// WithEphemeralDevSecret explicitly opts into generating an ephemeral in-memory JWT HMAC secret
// when no JWT provider is configured. Intended for local development and tests only.
func WithEphemeralDevSecret() Option {
	return func(b *Bundle) {
		b.ephemeralDevSecret = true
	}
}

// NewBundle constructs a complete auth stack with native stdlib/in-memory defaults.
// Defaults environment to "dev" unless overridden via WithEnvironment; panics if JWT is missing in non-dev/test environments.
func NewBundle(opts ...Option) *Bundle {
	allOpts := make([]Option, 0, len(opts)+1)
	allOpts = append(allOpts, WithEnvironment("dev"))
	allOpts = append(allOpts, opts...)
	b, err := NewBundleStrict(allOpts...)
	if err != nil {
		panic(err)
	}
	return b
}

// NewBundleStrict constructs a complete auth stack and returns an error if no JWT provider is configured outside dev/test.
func NewBundleStrict(opts ...Option) (*Bundle, error) {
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
		isDevOrTest := b.ephemeralDevSecret || b.environment == "dev" || b.environment == "development" || b.environment == "test"
		if !isDevOrTest {
			return nil, errors.New("defaults: JWT provider/secret must be configured outside dev/test (or pass WithEphemeralDevSecret)")
		}
		secret, err := auth.GenerateSecret(32)
		if err != nil {
			return nil, err
		}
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
	return b, nil
}

// WithJWTSecret configures an HMAC JWT provider with secret.
func WithJWTSecret(secret []byte) Option {
	return func(b *Bundle) {
		b.JWT = jwt.NewHMAC(secret)
	}
}
