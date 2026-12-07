package auth

import (
	"context"
	"errors"
	"sync"
)

// Authenticator is the primary inbound port used by transport middleware.
type Authenticator interface {
	Authenticate(ctx context.Context, cred Credential) (Principal, error)
}

// AuthProvider implements a specific authentication protocol (JWT, Session, API Key, OIDC).
type AuthProvider interface {
	Name() string
	Supports(scheme string) bool
	Verify(ctx context.Context, cred Credential) (Principal, error)
}

// ManagerOption configures AuthManager.
type ManagerOption func(*AuthManager)

// AuthManager orchestrates SecurityGuard hooks, AuthProvider verification, and SecurityEvent publishing.
type AuthManager struct {
	mu        sync.RWMutex
	providers []AuthProvider
	guards    []SecurityGuard
	events    EventPublisher
	clock     Clock
}

// NewManager constructs an AuthManager with functional options.
func NewManager(opts ...ManagerOption) *AuthManager {
	m := &AuthManager{
		clock: DefaultClock,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}
	return m
}

// WithProvider registers an AuthProvider on AuthManager.
func WithProvider(p AuthProvider) ManagerOption {
	return func(m *AuthManager) {
		if p != nil {
			m.providers = append(m.providers, p)
		}
	}
}

// WithGuard registers a SecurityGuard on AuthManager.
func WithGuard(g SecurityGuard) ManagerOption {
	return func(m *AuthManager) {
		if g != nil {
			m.guards = append(m.guards, g)
		}
	}
}

// WithEventPublisher attaches an EventPublisher for security lifecycle events.
func WithEventPublisher(pub EventPublisher) ManagerOption {
	return func(m *AuthManager) {
		m.events = pub
	}
}

// WithManagerClock overrides the clock used for emitted SecurityEvents.
func WithManagerClock(clk Clock) ManagerOption {
	return func(m *AuthManager) {
		if clk != nil {
			m.clock = clk
		}
	}
}

// RegisterProvider appends an AuthProvider to m at runtime.
func (m *AuthManager) RegisterProvider(p AuthProvider) {
	if p == nil {
		return
	}
	m.mu.Lock()
	m.providers = append(m.providers, p)
	m.mu.Unlock()
}

// RegisterGuard appends a SecurityGuard to m at runtime.
func (m *AuthManager) RegisterGuard(g SecurityGuard) {
	if g == nil {
		return
	}
	m.mu.Lock()
	m.guards = append(m.guards, g)
	m.mu.Unlock()
}

// Authenticate executes SecurityGuard.BeforeAuth -> matching AuthProviders -> SecurityGuard.AfterAuth.
func (m *AuthManager) Authenticate(ctx context.Context, cred Credential) (Principal, error) {
	m.mu.RLock()
	providers := append([]AuthProvider(nil), m.providers...)
	guards := append([]SecurityGuard(nil), m.guards...)
	events := m.events
	clk := m.clock
	m.mu.RUnlock()

	var matching []AuthProvider
	for _, p := range providers {
		if p.Supports(cred.Scheme) {
			matching = append(matching, p)
		}
	}
	if len(matching) == 0 {
		return Principal{}, ErrProviderNotFound
	}

	for _, g := range guards {
		if err := g.BeforeAuth(ctx, cred); err != nil {
			if events != nil {
				events.Publish(ctx, SecurityEvent{
					Type:       "auth.guard.blocked",
					Severity:   SeverityWarn,
					RequestID:  RequestIDFromContext(ctx),
					Client:     cred.Client,
					Details:    map[string]any{"guard": g.Name(), "scheme": cred.Scheme, "error": err.Error()},
					OccurredAt: clk(),
				})
			}
			return Principal{}, err
		}
	}

	var (
		principal Principal
		authErr   error = ErrUnauthenticated
	)
	for _, p := range matching {
		res, err := p.Verify(ctx, cred)
		if err == nil {
			principal = res
			authErr = nil
			break
		}
		authErr = err
		if !errors.Is(err, ErrInvalidCredential) && !errors.Is(err, ErrInvalidToken) {
			break
		}
	}

	var pPtr *Principal
	if authErr == nil {
		pPtr = &principal
	}

	for _, g := range guards {
		if err := g.AfterAuth(ctx, cred, pPtr, authErr); err != nil {
			if authErr == nil {
				authErr = err
				pPtr = nil
			}
		}
	}

	if events != nil {
		reqID := RequestIDFromContext(ctx)
		if authErr == nil {
			events.Publish(ctx, SecurityEvent{
				Type:        "auth.succeeded",
				Severity:    SeverityInfo,
				PrincipalID: principal.ID,
				TenantID:    principal.TenantID,
				RequestID:   reqID,
				Client:      cred.Client,
				Details:     map[string]any{"method": principal.AuthMethod, "scheme": cred.Scheme},
				OccurredAt:  clk(),
			})
		} else {
			events.Publish(ctx, SecurityEvent{
				Type:       "auth.failed",
				Severity:   SeverityInfo,
				RequestID:  reqID,
				Client:     cred.Client,
				Details:    map[string]any{"scheme": cred.Scheme, "error": authErr.Error()},
				OccurredAt: clk(),
			})
		}
	}

	if authErr != nil {
		return Principal{}, authErr
	}
	return principal, nil
}

var _ Authenticator = (*AuthManager)(nil)
