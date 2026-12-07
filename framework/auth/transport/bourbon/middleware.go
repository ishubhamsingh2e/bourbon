package bourbon

import (
	"errors"
	"net/http"
	"strings"

	"github.com/ishubhamsingh2e/bourbon/framework/auth"
	"github.com/ishubhamsingh2e/bourbon/framework/core"
)

// CredentialExtractor extracts an auth.Credential from *core.Context.
type CredentialExtractor func(c *core.Context, client auth.ClientContext) (auth.Credential, bool)

// ClientContextExtractor extracts an auth.ClientContext from *core.Context.
type ClientContextExtractor func(c *core.Context) auth.ClientContext

// ErrorHandler transforms an authentication/authorization failure into a Bourbon handler error.
type ErrorHandler func(c *core.Context, status int, err error) error

// Option configures Bourbon auth middlewares.
type Option func(*config)

type config struct {
	sessionCookie string
	apiKeyHeader  string
	credExtractor CredentialExtractor
	clientExtract ClientContextExtractor
	errorHandler  ErrorHandler
}

func defaultConfig(opts ...Option) config {
	cfg := config{
		sessionCookie: "__Host-bourbon_session",
		apiKeyHeader:  "X-API-Key",
		errorHandler:  defaultErrorHandler,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if cfg.clientExtract == nil {
		cfg.clientExtract = func(c *core.Context) auth.ClientContext {
			return ExtractClientContext(c)
		}
	}
	if cfg.credExtractor == nil {
		cfg.credExtractor = func(c *core.Context, client auth.ClientContext) (auth.Credential, bool) {
			if authz := c.Header("Authorization"); authz != "" {
				if tok, ok := cutPrefixFold(authz, "Bearer "); ok && tok != "" {
					return auth.Credential{Scheme: "bearer", Raw: strings.TrimSpace(tok), Client: client}, true
				}
				if key, ok := cutPrefixFold(authz, "ApiKey "); ok && key != "" {
					return auth.Credential{Scheme: "apikey", Raw: strings.TrimSpace(key), Client: client}, true
				}
			}
			if key := strings.TrimSpace(c.Header(cfg.apiKeyHeader)); key != "" {
				return auth.Credential{Scheme: "apikey", Raw: key, Client: client}, true
			}
			if ck := c.Cookie(cfg.sessionCookie); ck != "" {
				return auth.Credential{Scheme: "session", Raw: ck, Client: client}, true
			}
			return auth.Credential{}, false
		}
	}
	return cfg
}

// WithSessionCookieName overrides the session cookie name inspected by default CredentialExtractor.
func WithSessionCookieName(name string) Option {
	return func(c *config) {
		if name != "" {
			c.sessionCookie = name
		}
	}
}

// WithAPIKeyHeader overrides the API key header inspected by default CredentialExtractor.
func WithAPIKeyHeader(header string) Option {
	return func(c *config) {
		if header != "" {
			c.apiKeyHeader = header
		}
	}
}

// WithCredentialExtractor overrides credential extraction.
func WithCredentialExtractor(fn CredentialExtractor) Option {
	return func(c *config) { c.credExtractor = fn }
}

// WithClientContextExtractor overrides ClientContext extraction.
func WithClientContextExtractor(fn ClientContextExtractor) Option {
	return func(c *config) { c.clientExtract = fn }
}

// WithErrorHandler overrides auth error responses.
func WithErrorHandler(fn ErrorHandler) Option {
	return func(c *config) { c.errorHandler = fn }
}

// RequireAuth enforces authentication via authenticator and attaches Principal to c.Context().
func RequireAuth(authenticator auth.Authenticator, opts ...Option) core.MiddlewareFunc[core.HandlerFunc] {
	cfg := defaultConfig(opts...)
	return func(next core.HandlerFunc) core.HandlerFunc {
		return func(c *core.Context) error {
			client := cfg.clientExtract(c)
			cred, ok := cfg.credExtractor(c, client)
			if !ok {
				return cfg.errorHandler(c, http.StatusUnauthorized, auth.ErrUnauthenticated)
			}
			reqCtx := auth.WithRequestID(c.Context(), c.Header("X-Request-ID"))
			p, err := authenticator.Authenticate(reqCtx, cred)
			if err != nil {
				status := http.StatusUnauthorized
				if errors.Is(err, auth.ErrLockedOut) {
					status = http.StatusTooManyRequests
				}
				return cfg.errorHandler(c, status, err)
			}
			ctx := auth.WithClientContext(reqCtx, client)
			ctx = auth.WithPrincipal(ctx, p)
			c.WithContext(ctx)
			return next(c)
		}
	}
}

// OptionalAuth attaches Principal when valid credentials are present, continuing otherwise.
func OptionalAuth(authenticator auth.Authenticator, opts ...Option) core.MiddlewareFunc[core.HandlerFunc] {
	cfg := defaultConfig(opts...)
	return func(next core.HandlerFunc) core.HandlerFunc {
		return func(c *core.Context) error {
			client := cfg.clientExtract(c)
			ctx := auth.WithClientContext(c.Context(), client)
			if cred, ok := cfg.credExtractor(c, client); ok {
				if p, err := authenticator.Authenticate(ctx, cred); err == nil {
					ctx = auth.WithPrincipal(ctx, p)
				}
			}
			c.WithContext(ctx)
			return next(c)
		}
	}
}

// RequireRole enforces that the authenticated Principal holds all specified roles.
func RequireRole(roles ...string) core.MiddlewareFunc[core.HandlerFunc] {
	return func(next core.HandlerFunc) core.HandlerFunc {
		return func(c *core.Context) error {
			p, ok := auth.PrincipalFromContext(c.Context())
			if !ok {
				return defaultErrorHandler(c, http.StatusUnauthorized, auth.ErrUnauthenticated)
			}
			for _, role := range roles {
				if !p.HasRole(role) {
					return defaultErrorHandler(c, http.StatusForbidden, auth.ErrUnauthorized)
				}
			}
			return next(c)
		}
	}
}

// RequireAnyRole enforces that the authenticated Principal holds at least one of the specified roles.
func RequireAnyRole(roles ...string) core.MiddlewareFunc[core.HandlerFunc] {
	return func(next core.HandlerFunc) core.HandlerFunc {
		return func(c *core.Context) error {
			p, ok := auth.PrincipalFromContext(c.Context())
			if !ok || !p.HasAnyRole(roles...) {
				return defaultErrorHandler(c, http.StatusForbidden, auth.ErrUnauthorized)
			}
			return next(c)
		}
	}
}

// RequirePermission enforces all specified permissions via authorizer.
func RequirePermission(authorizer auth.Authorizer, permissions ...auth.Permission) core.MiddlewareFunc[core.HandlerFunc] {
	return RequireAllPermissions(authorizer, permissions...)
}

// RequireAllPermissions enforces that the Principal holds all specified permissions.
func RequireAllPermissions(authorizer auth.Authorizer, permissions ...auth.Permission) core.MiddlewareFunc[core.HandlerFunc] {
	return func(next core.HandlerFunc) core.HandlerFunc {
		return func(c *core.Context) error {
			p, ok := auth.PrincipalFromContext(c.Context())
			if !ok {
				return defaultErrorHandler(c, http.StatusUnauthorized, auth.ErrUnauthenticated)
			}
			allowed, err := authorizer.CanAll(c.Context(), p, permissions...)
			if err != nil || !allowed {
				return defaultErrorHandler(c, http.StatusForbidden, auth.ErrUnauthorized)
			}
			return next(c)
		}
	}
}

// RequireAnyPermission enforces that the Principal holds at least one specified permission.
func RequireAnyPermission(authorizer auth.Authorizer, permissions ...auth.Permission) core.MiddlewareFunc[core.HandlerFunc] {
	return func(next core.HandlerFunc) core.HandlerFunc {
		return func(c *core.Context) error {
			p, ok := auth.PrincipalFromContext(c.Context())
			if !ok {
				return defaultErrorHandler(c, http.StatusUnauthorized, auth.ErrUnauthenticated)
			}
			allowed, err := authorizer.CanAny(c.Context(), p, permissions...)
			if err != nil || !allowed {
				return defaultErrorHandler(c, http.StatusForbidden, auth.ErrUnauthorized)
			}
			return next(c)
		}
	}
}

// RequireAMR enforces step-up authentication method references (e.g. "mfa").
func RequireAMR(methods ...string) core.MiddlewareFunc[core.HandlerFunc] {
	return func(next core.HandlerFunc) core.HandlerFunc {
		return func(c *core.Context) error {
			p, ok := auth.PrincipalFromContext(c.Context())
			if !ok {
				return defaultErrorHandler(c, http.StatusUnauthorized, auth.ErrUnauthenticated)
			}
			if !p.HasAMR(methods...) {
				return defaultErrorHandler(c, http.StatusForbidden, auth.ErrAMRRequired)
			}
			return next(c)
		}
	}
}

func defaultErrorHandler(c *core.Context, status int, err error) error {
	errType := "https://bourbon.dev/errors/unauthenticated"
	title := http.StatusText(status)
	if status == http.StatusForbidden {
		errType = "https://bourbon.dev/errors/unauthorized"
	} else if status == http.StatusTooManyRequests {
		errType = "https://bourbon.dev/errors/rate-limited"
	}
	p := &core.ProblemDetail{
		Type:     errType,
		Title:    title,
		Status:   status,
		Detail:   err.Error(),
		Instance: c.Path(),
	}
	return &core.Error{Status: status, Message: title, Err: err, Problem: p}
}

func cutPrefixFold(s, prefix string) (string, bool) {
	if len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix) {
		return s[len(prefix):], true
	}
	return "", false
}
