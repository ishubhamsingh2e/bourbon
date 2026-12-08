// Package bruteforce provides a CacheStore-backed sliding-window lockout SecurityGuard.
package bruteforce

import (
	"context"
	"errors"
	"time"

	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/mem"
	"github.com/ishubhamsingh2e/bourbon/framework/auth"
)

// KeyFunc derives the rate-limiting / lockout key from a Credential.
type KeyFunc func(ctx context.Context, cred auth.Credential) string

// Option configures Guard.
type Option func(*Guard)

// Guard implements auth.SecurityGuard for brute-force lockout protection.
type Guard struct {
	cache       auth.CacheStore
	events      auth.EventPublisher
	maxAttempts int64
	window      time.Duration
	lockout     time.Duration
	keyFunc     KeyFunc
	clock       auth.Clock
}

// New constructs a brute-force Guard with native in-memory CacheStore defaults.
func New(opts ...Option) *Guard {
	g := &Guard{
		maxAttempts: 5,
		window:      15 * time.Minute,
		lockout:     15 * time.Minute,
		clock:       auth.DefaultClock,
		keyFunc: func(_ context.Context, cred auth.Credential) string {
			return cred.Scheme + ":" + cred.Client.IP
		},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(g)
		}
	}
	if g.cache == nil {
		g.cache = mem.NewCacheStore(g.clock)
	}
	return g
}

// WithCacheStore overrides the CacheStore used for attempt counters and lockouts.
func WithCacheStore(c auth.CacheStore) Option {
	return func(g *Guard) { g.cache = c }
}

// WithEventPublisher attaches an EventPublisher for lockout alerts.
func WithEventPublisher(pub auth.EventPublisher) Option {
	return func(g *Guard) { g.events = pub }
}

// WithMaxAttempts sets the failed attempt threshold before locking out (default 5).
func WithMaxAttempts(n int64) Option {
	return func(g *Guard) {
		if n > 0 {
			g.maxAttempts = n
		}
	}
}

// WithWindow sets the failure counting window (default 15m).
func WithWindow(d time.Duration) Option {
	return func(g *Guard) {
		if d > 0 {
			g.window = d
		}
	}
}

// WithLockoutDuration sets how long a locked key stays blocked (default 15m).
func WithLockoutDuration(d time.Duration) Option {
	return func(g *Guard) {
		if d > 0 {
			g.lockout = d
		}
	}
}

// WithKeyFunc overrides how attempts are keyed (defaults to scheme + client IP).
func WithKeyFunc(fn KeyFunc) Option {
	return func(g *Guard) {
		if fn != nil {
			g.keyFunc = fn
		}
	}
}

// WithClock overrides the clock used for SecurityEvent timestamps.
func WithClock(clk auth.Clock) Option {
	return func(g *Guard) {
		if clk != nil {
			g.clock = clk
		}
	}
}

func (g *Guard) Name() string { return "bruteforce" }

func (g *Guard) BeforeAuth(ctx context.Context, cred auth.Credential) error {
	key := g.keyFunc(ctx, cred)
	if key == "" {
		return nil
	}
	if _, err := g.cache.Get(ctx, "auth:bf:lock:"+key); err == nil {
		return auth.ErrLockedOut
	}
	return nil
}

func (g *Guard) AfterAuth(ctx context.Context, cred auth.Credential, _ *auth.Principal, authErr error) error {
	key := g.keyFunc(ctx, cred)
	if key == "" {
		return nil
	}
	attemptKey := "auth:bf:att:" + key
	if authErr == nil {
		_ = g.cache.Delete(ctx, attemptKey)
		return nil
	}
	if errors.Is(authErr, auth.ErrLockedOut) || errors.Is(authErr, auth.ErrProviderNotFound) {
		return nil
	}

	count, err := g.cache.Increment(ctx, attemptKey, g.window)
	if err != nil {
		return nil
	}
	if count >= g.maxAttempts {
		_ = g.cache.Set(ctx, "auth:bf:lock:"+key, []byte("1"), g.lockout)
		if g.events != nil {
			g.events.Publish(ctx, auth.SecurityEvent{
				Type:       "auth.bruteforce.locked",
				Severity:   auth.SeverityWarn,
				Client:     cred.Client,
				Details:    map[string]any{"key": key, "attempts": count, "lockout": g.lockout.String()},
				OccurredAt: g.clock(),
			})
		}
	}
	return nil
}

var _ auth.SecurityGuard = (*Guard)(nil)
