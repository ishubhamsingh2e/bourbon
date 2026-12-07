package http

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/ishubhamsingh2e/bourbon/framework/auth"
)

// CredentialExtractor extracts an auth.Credential from an incoming *http.Request.
type CredentialExtractor func(r *http.Request, client auth.ClientContext) (auth.Credential, bool)

// ClientContextExtractor extracts an auth.ClientContext from an incoming *http.Request.
type ClientContextExtractor func(r *http.Request) auth.ClientContext

// ErrorHandler writes HTTP error responses when authentication or authorization fails.
type ErrorHandler func(w http.ResponseWriter, r *http.Request, status int, err error)

// Option configures the stdlib HTTP auth middlewares.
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
		cfg.clientExtract = func(r *http.Request) auth.ClientContext {
			return ExtractClientContext(r)
		}
	}
	if cfg.credExtractor == nil {
		cfg.credExtractor = func(r *http.Request, client auth.ClientContext) (auth.Credential, bool) {
			if authz := r.Header.Get("Authorization"); authz != "" {
				if tok, ok := cutPrefixFold(authz, "Bearer "); ok && tok != "" {
					return auth.Credential{Scheme: "bearer", Raw: strings.TrimSpace(tok), Client: client}, true
				}
				if key, ok := cutPrefixFold(authz, "ApiKey "); ok && key != "" {
					return auth.Credential{Scheme: "apikey", Raw: strings.TrimSpace(key), Client: client}, true
				}
			}
			if key := strings.TrimSpace(r.Header.Get(cfg.apiKeyHeader)); key != "" {
				return auth.Credential{Scheme: "apikey", Raw: key, Client: client}, true
			}
			if ck, err := r.Cookie(cfg.sessionCookie); err == nil && ck.Value != "" {
				return auth.Credential{Scheme: "session", Raw: ck.Value, Client: client}, true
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

// WithClientContextExtractor overrides ClientContext extraction (e.g. TrustedProxies).
func WithClientContextExtractor(fn ClientContextExtractor) Option {
	return func(c *config) { c.clientExtract = fn }
}

// WithErrorHandler overrides HTTP error response rendering.
func WithErrorHandler(fn ErrorHandler) Option {
	return func(c *config) { c.errorHandler = fn }
}

// Authenticate enforces authentication via authenticator and attaches Principal to r.Context().
func Authenticate(authenticator auth.Authenticator, opts ...Option) func(http.Handler) http.Handler {
	cfg := defaultConfig(opts...)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			client := cfg.clientExtract(r)
			cred, ok := cfg.credExtractor(r, client)
			if !ok {
				cfg.errorHandler(w, r, http.StatusUnauthorized, auth.ErrUnauthenticated)
				return
			}
			reqCtx := auth.WithRequestID(r.Context(), r.Header.Get("X-Request-ID"))
			p, err := authenticator.Authenticate(reqCtx, cred)
			if err != nil {
				status := http.StatusUnauthorized
				if err == auth.ErrLockedOut {
					status = http.StatusTooManyRequests
				}
				cfg.errorHandler(w, r, status, err)
				return
			}
			ctx := auth.WithClientContext(reqCtx, client)
			ctx = auth.WithPrincipal(ctx, p)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// OptionalAuthenticate attaches Principal if credentials are present and valid, continuing otherwise.
func OptionalAuthenticate(authenticator auth.Authenticator, opts ...Option) func(http.Handler) http.Handler {
	cfg := defaultConfig(opts...)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			client := cfg.clientExtract(r)
			ctx := auth.WithClientContext(r.Context(), client)
			if cred, ok := cfg.credExtractor(r, client); ok {
				if p, err := authenticator.Authenticate(ctx, cred); err == nil {
					ctx = auth.WithPrincipal(ctx, p)
				}
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RequirePermission enforces all required permissions via authorizer.
func RequirePermission(authorizer auth.Authorizer, required ...auth.Permission) func(http.Handler) http.Handler {
	return RequireAllPermissions(authorizer, required...)
}

// RequireAllPermissions enforces that the authenticated Principal holds all required permissions.
func RequireAllPermissions(authorizer auth.Authorizer, required ...auth.Permission) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := auth.PrincipalFromContext(r.Context())
			if !ok {
				defaultErrorHandler(w, r, http.StatusUnauthorized, auth.ErrUnauthenticated)
				return
			}
			allowed, err := authorizer.CanAll(r.Context(), p, required...)
			if err != nil || !allowed {
				defaultErrorHandler(w, r, http.StatusForbidden, auth.ErrUnauthorized)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireAnyPermission enforces that the authenticated Principal holds at least one required permission.
func RequireAnyPermission(authorizer auth.Authorizer, required ...auth.Permission) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := auth.PrincipalFromContext(r.Context())
			if !ok {
				defaultErrorHandler(w, r, http.StatusUnauthorized, auth.ErrUnauthenticated)
				return
			}
			allowed, err := authorizer.CanAny(r.Context(), p, required...)
			if err != nil || !allowed {
				defaultErrorHandler(w, r, http.StatusForbidden, auth.ErrUnauthorized)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireRole enforces that the authenticated Principal holds all specified roles.
func RequireRole(roles ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := auth.PrincipalFromContext(r.Context())
			if !ok {
				defaultErrorHandler(w, r, http.StatusUnauthorized, auth.ErrUnauthenticated)
				return
			}
			for _, role := range roles {
				if !p.HasRole(role) {
					defaultErrorHandler(w, r, http.StatusForbidden, auth.ErrUnauthorized)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireAnyRole enforces that the authenticated Principal holds at least one of the specified roles.
func RequireAnyRole(roles ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := auth.PrincipalFromContext(r.Context())
			if !ok || !p.HasAnyRole(roles...) {
				defaultErrorHandler(w, r, http.StatusForbidden, auth.ErrUnauthorized)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireAMR enforces step-up authentication method references (e.g., "mfa").
func RequireAMR(methods ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := auth.PrincipalFromContext(r.Context())
			if !ok {
				defaultErrorHandler(w, r, http.StatusUnauthorized, auth.ErrUnauthenticated)
				return
			}
			if !p.HasAMR(methods...) {
				defaultErrorHandler(w, r, http.StatusForbidden, auth.ErrAMRRequired)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func defaultErrorHandler(w http.ResponseWriter, r *http.Request, status int, err error) {
	w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status":   status,
		"title":    http.StatusText(status),
		"detail":   err.Error(),
		"instance": r.URL.Path,
	})
}

func cutPrefixFold(s, prefix string) (string, bool) {
	if len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix) {
		return s[len(prefix):], true
	}
	return "", false
}
