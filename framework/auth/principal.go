// Package auth provides a zero-dependency hexagonal authentication, authorization,
// token rotation, and security-guard engine with native Go stdlib defaults and full overrideability.
package auth

import (
	"context"
	"maps"
	"net/netip"
	"slices"
	"strings"
)

type principalContextKey struct{}
type clientContextKey struct{}
type requestIDContextKey struct{}

// Principal represents any authenticated actor (human, service account, API client).
type Principal struct {
	ID          string
	TenantID    string
	Roles       []string
	Permissions []Permission   // Direct permissions (optional override/addition to roles)
	SessionID   string         // Empty for stateless auth (JWT/API Key)
	AuthMethod  string         // "jwt", "session", "oidc", "apikey"
	AMR         []string       // Authentication Methods References (e.g., ["pwd", "mfa"])
	Metadata    map[string]any // Arbitrary host-specific claims
}

// HasRole reports whether the principal has the specified role.
func (p Principal) HasRole(role string) bool {
	return slices.Contains(p.Roles, role)
}

// HasAnyRole reports whether the principal has at least one of the specified roles.
func (p Principal) HasAnyRole(roles ...string) bool {
	for _, target := range roles {
		if slices.Contains(p.Roles, target) {
			return true
		}
	}
	return false
}

// HasAMR reports whether the principal satisfies all specified authentication method references.
func (p Principal) HasAMR(methods ...string) bool {
	for _, m := range methods {
		if !slices.Contains(p.AMR, m) {
			return false
		}
	}
	return true
}

// Clone returns a deep-enough copy of Principal so callers can mutate slices/maps safely.
func (p Principal) Clone() Principal {
	cp := p
	cp.Roles = slices.Clone(p.Roles)
	cp.Permissions = slices.Clone(p.Permissions)
	cp.AMR = slices.Clone(p.AMR)
	if p.Metadata != nil {
		cp.Metadata = maps.Clone(p.Metadata)
	}
	return cp
}

// ClientContext captures network and device signals for hijack & anomaly evaluation.
type ClientContext struct {
	IP          string
	Subnet      string // Normalized /24 (IPv4) or /48 (IPv6)
	UserAgent   string
	Fingerprint string // Device hash or TLS JA4 fingerprint
	Country     string
	ASN         string
}

// NormalizeSubnet normalizes ip into a /24 (IPv4) or /48 (IPv6) CIDR prefix string.
func NormalizeSubnet(ip string) string {
	addr, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil {
		return ""
	}
	addr = addr.Unmap()
	bits := 24
	if addr.Is6() {
		bits = 48
	}
	prefix, err := addr.Prefix(bits)
	if err != nil {
		return ""
	}
	return prefix.String()
}

// Credential wraps raw inbound authentication material.
type Credential struct {
	Scheme string // "bearer", "session", "apikey", "oauth2"
	Raw    string
	Client ClientContext
}

// WithPrincipal returns a copy of ctx carrying p.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalContextKey{}, p)
}

// PrincipalFromContext extracts the authenticated Principal from ctx.
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	if ctx == nil {
		return Principal{}, false
	}
	p, ok := ctx.Value(principalContextKey{}).(Principal)
	return p, ok
}

// WithClientContext returns a copy of ctx carrying c.
func WithClientContext(ctx context.Context, c ClientContext) context.Context {
	return context.WithValue(ctx, clientContextKey{}, c)
}

// ClientContextFromContext extracts ClientContext from ctx.
func ClientContextFromContext(ctx context.Context) (ClientContext, bool) {
	if ctx == nil {
		return ClientContext{}, false
	}
	c, ok := ctx.Value(clientContextKey{}).(ClientContext)
	return c, ok
}

// WithRequestID returns a copy of ctx carrying a correlation request ID for SecurityEvent tracing.
func WithRequestID(ctx context.Context, reqID string) context.Context {
	if reqID == "" {
		return ctx
	}
	return context.WithValue(ctx, requestIDContextKey{}, reqID)
}

// RequestIDFromContext extracts the correlation request ID from ctx.
func RequestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(requestIDContextKey{}).(string)
	return id
}
