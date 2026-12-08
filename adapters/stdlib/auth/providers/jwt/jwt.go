// Package jwt provides a pure Go stdlib JWT AuthProvider and AccessTokenIssuer
// supporting HMAC, EdDSA (Ed25519), RSA (PKCS1v15 & PSS), and ECDSA (ES256/ES384).
package jwt

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"math/big"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/auth"
)

// ClaimsMapper converts verified raw JWT claims into an auth.Principal.
type ClaimsMapper func(claims map[string]any) (auth.Principal, error)

// Option configures Provider.
type Option func(*Provider)

// Provider implements auth.AuthProvider ("bearer") and auth.AccessTokenIssuer using stdlib crypto.
type Provider struct {
	mu           sync.RWMutex
	alg          string
	allowedAlgs  []string
	signingKey   any
	signingKID   string
	verifyKeys   map[string]any // kid -> public/hmac key
	defaultKey   any
	issuer       string
	audience     string
	clockSkew    time.Duration
	clock        auth.Clock
	claimsMapper ClaimsMapper
}

// New constructs a JWT Provider with functional options.
func New(opts ...Option) *Provider {
	p := &Provider{
		verifyKeys: make(map[string]any),
		clockSkew:  30 * time.Second,
		clock:      auth.DefaultClock,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	if len(p.allowedAlgs) == 0 && p.alg != "" {
		p.allowedAlgs = []string{p.alg}
	}
	return p
}

// NewHMAC constructs an HS256 JWT Provider using secret.
func NewHMAC(secret []byte, opts ...Option) *Provider {
	base := []Option{
		WithAlgorithm("HS256"),
		WithSigningKey("", secret),
		WithVerifyKey("", secret),
	}
	return New(append(base, opts...)...)
}

// NewEdDSA constructs an Ed25519 JWT Provider.
func NewEdDSA(priv ed25519.PrivateKey, pub ed25519.PublicKey, opts ...Option) *Provider {
	base := []Option{
		WithAlgorithm("EdDSA"),
		WithSigningKey("", priv),
		WithVerifyKey("", pub),
	}
	return New(append(base, opts...)...)
}

// WithAlgorithm sets the signing algorithm (e.g. "HS256", "EdDSA", "RS256", "PS256", "ES256").
func WithAlgorithm(alg string) Option {
	return func(p *Provider) { p.alg = alg }
}

// WithAllowedAlgorithms restricts accepted incoming JWT "alg" headers.
func WithAllowedAlgorithms(algs ...string) Option {
	return func(p *Provider) { p.allowedAlgs = slices.Clone(algs) }
}

// WithSigningKey sets the private/HMAC key and optional kid used when issuing tokens.
func WithSigningKey(kid string, key any) Option {
	return func(p *Provider) {
		p.signingKID = kid
		p.signingKey = key
	}
}

// WithVerifyKey registers a verification key (empty kid sets the default fallback key).
func WithVerifyKey(kid string, key any) Option {
	return func(p *Provider) {
		if kid == "" {
			p.defaultKey = key
		} else {
			p.verifyKeys[kid] = key
		}
	}
}

// WithIssuer enforces the "iss" claim on verification and sets it on issuance.
func WithIssuer(iss string) Option {
	return func(p *Provider) { p.issuer = iss }
}

// WithAudience enforces the "aud" claim on verification and sets it on issuance.
func WithAudience(aud string) Option {
	return func(p *Provider) { p.audience = aud }
}

// WithClockSkew sets acceptable clock drift for exp/nbf checks (default 30s).
func WithClockSkew(d time.Duration) Option {
	return func(p *Provider) { p.clockSkew = d }
}

// WithClock overrides the clock used for iat/exp/nbf checks.
func WithClock(clk auth.Clock) Option {
	return func(p *Provider) {
		if clk != nil {
			p.clock = clk
		}
	}
}

// WithClaimsMapper overrides how verified JWT claims map to auth.Principal.
func WithClaimsMapper(fn ClaimsMapper) Option {
	return func(p *Provider) { p.claimsMapper = fn }
}

func (p *Provider) Name() string                { return "jwt" }
func (p *Provider) Supports(scheme string) bool { return strings.EqualFold(scheme, "bearer") }

// IssueAccessToken implements auth.AccessTokenIssuer.
func (p *Provider) IssueAccessToken(_ context.Context, principal auth.Principal, ttl time.Duration) (string, error) {
	if p.signingKey == nil {
		return "", errors.New("jwt: no signing key configured")
	}
	alg := p.alg
	if alg == "" {
		alg = "HS256"
	}

	now := p.clock()
	header := map[string]any{"alg": alg, "typ": "JWT"}
	if p.signingKID != "" {
		header["kid"] = p.signingKID
	}

	claims := map[string]any{
		"sub": principal.ID,
		"iat": now.Unix(),
		"exp": now.Add(ttl).Unix(),
	}
	if p.issuer != "" {
		claims["iss"] = p.issuer
	}
	if p.audience != "" {
		claims["aud"] = p.audience
	}
	if principal.TenantID != "" {
		claims["tid"] = principal.TenantID
	}
	if len(principal.Roles) > 0 {
		claims["roles"] = principal.Roles
	}
	if len(principal.Permissions) > 0 {
		perms := make([]string, len(principal.Permissions))
		for i, perm := range principal.Permissions {
			perms[i] = string(perm)
		}
		claims["permissions"] = perms
	}
	if len(principal.AMR) > 0 {
		claims["amr"] = principal.AMR
	}
	for k, v := range principal.Metadata {
		if _, reserved := claims[k]; !reserved {
			claims[k] = v
		}
	}

	hdrJSON, err := json.Marshal(header)
	if err != nil {
		return "", err
	}
	clmJSON, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}

	signingInput := base64.RawURLEncoding.EncodeToString(hdrJSON) + "." + base64.RawURLEncoding.EncodeToString(clmJSON)
	sig, err := signPayload(alg, p.signingKey, []byte(signingInput))
	if err != nil {
		return "", err
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// Verify implements auth.AuthProvider.
func (p *Provider) Verify(_ context.Context, cred auth.Credential) (auth.Principal, error) {
	if cred.Raw == "" {
		return auth.Principal{}, auth.ErrUnauthenticated
	}
	parts := strings.Split(cred.Raw, ".")
	if len(parts) != 3 {
		return auth.Principal{}, auth.ErrInvalidToken
	}

	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return auth.Principal{}, auth.ErrInvalidToken
	}
	var header struct {
		Alg string `json:"alg"`
		KID string `json:"kid"`
	}
	if err := json.Unmarshal(hdrBytes, &header); err != nil {
		return auth.Principal{}, auth.ErrInvalidToken
	}
	if header.Alg == "" || strings.EqualFold(header.Alg, "none") {
		return auth.Principal{}, auth.ErrInvalidToken
	}
	if len(p.allowedAlgs) > 0 && !slices.Contains(p.allowedAlgs, header.Alg) {
		return auth.Principal{}, auth.ErrInvalidToken
	}

	key := p.lookupKey(header.KID)
	if key == nil {
		return auth.Principal{}, auth.ErrInvalidToken
	}

	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return auth.Principal{}, auth.ErrInvalidToken
	}
	signingInput := []byte(parts[0] + "." + parts[1])
	if !verifySignature(header.Alg, key, signingInput, sigBytes) {
		return auth.Principal{}, auth.ErrInvalidToken
	}

	clmBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return auth.Principal{}, auth.ErrInvalidToken
	}
	var claims map[string]any
	if err := json.Unmarshal(clmBytes, &claims); err != nil {
		return auth.Principal{}, auth.ErrInvalidToken
	}

	now := p.clock().Unix()
	skew := int64(p.clockSkew.Seconds())

	if exp, ok := numericClaim(claims, "exp"); ok && now-skew > exp {
		return auth.Principal{}, auth.ErrTokenExpired
	}
	if nbf, ok := numericClaim(claims, "nbf"); ok && now+skew < nbf {
		return auth.Principal{}, auth.ErrInvalidToken
	}
	if p.issuer != "" {
		if iss, _ := claims["iss"].(string); iss != p.issuer {
			return auth.Principal{}, auth.ErrInvalidToken
		}
	}
	if p.audience != "" && !matchesAudience(claims["aud"], p.audience) {
		return auth.Principal{}, auth.ErrInvalidToken
	}

	if p.claimsMapper != nil {
		return p.claimsMapper(claims)
	}
	return defaultClaimsToPrincipal(claims), nil
}

func (p *Provider) lookupKey(kid string) any {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if kid != "" {
		if k, ok := p.verifyKeys[kid]; ok {
			return k
		}
	}
	return p.defaultKey
}

func defaultClaimsToPrincipal(claims map[string]any) auth.Principal {
	sub, _ := claims["sub"].(string)
	tid, _ := claims["tid"].(string)
	if tid == "" {
		tid, _ = claims["tenant_id"].(string)
	}

	p := auth.Principal{
		ID:         sub,
		TenantID:   tid,
		Roles:      stringSliceClaim(claims["roles"]),
		AMR:        stringSliceClaim(claims["amr"]),
		AuthMethod: "jwt",
		Metadata:   make(map[string]any),
	}
	for _, perm := range stringSliceClaim(claims["permissions"]) {
		p.Permissions = append(p.Permissions, auth.Permission(perm))
	}
	for k, v := range claims {
		switch k {
		case "sub", "tid", "tenant_id", "roles", "permissions", "amr", "exp", "nbf", "iat", "iss", "aud":
		default:
			p.Metadata[k] = v
		}
	}
	return p
}

func numericClaim(claims map[string]any, key string) (int64, bool) {
	v, ok := claims[key]
	if !ok {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return int64(n), true
	case int64:
		return n, true
	}
	return 0, false
}

func stringSliceClaim(v any) []string {
	raw, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

func matchesAudience(raw any, expected string) bool {
	switch a := raw.(type) {
	case string:
		return a == expected
	case []any:
		for _, item := range a {
			if s, ok := item.(string); ok && s == expected {
				return true
			}
		}
	}
	return false
}

func signPayload(alg string, key any, input []byte) ([]byte, error) {
	switch alg {
	case "HS256", "HS384", "HS512":
		secret, ok := key.([]byte)
		if !ok {
			return nil, fmt.Errorf("jwt: %s requires []byte key", alg)
		}
		mac := hmac.New(hashFuncForAlg(alg), secret)
		mac.Write(input)
		return mac.Sum(nil), nil

	case "EdDSA":
		priv, ok := key.(ed25519.PrivateKey)
		if !ok {
			return nil, errors.New("jwt: EdDSA requires ed25519.PrivateKey")
		}
		return ed25519.Sign(priv, input), nil

	case "RS256", "RS384", "RS512":
		priv, ok := key.(*rsa.PrivateKey)
		if !ok {
			return nil, fmt.Errorf("jwt: %s requires *rsa.PrivateKey", alg)
		}
		hAlg := cryptoHashForAlg(alg)
		h := hAlg.New()
		h.Write(input)
		return rsa.SignPKCS1v15(rand.Reader, priv, hAlg, h.Sum(nil))

	case "PS256":
		priv, ok := key.(*rsa.PrivateKey)
		if !ok {
			return nil, errors.New("jwt: PS256 requires *rsa.PrivateKey")
		}
		h := sha256.Sum256(input)
		return rsa.SignPSS(rand.Reader, priv, crypto.SHA256, h[:], &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash})

	case "ES256", "ES384":
		priv, ok := key.(*ecdsa.PrivateKey)
		if !ok {
			return nil, fmt.Errorf("jwt: %s requires *ecdsa.PrivateKey", alg)
		}
		hAlg := cryptoHashForAlg(alg)
		h := hAlg.New()
		h.Write(input)
		r, s, err := ecdsa.Sign(rand.Reader, priv, h.Sum(nil))
		if err != nil {
			return nil, err
		}
		size := ecdsaCoordSize(alg)
		out := make([]byte, 2*size)
		r.FillBytes(out[:size])
		s.FillBytes(out[size:])
		return out, nil

	default:
		return nil, fmt.Errorf("jwt: unsupported algorithm %q", alg)
	}
}

func verifySignature(alg string, key any, input, sig []byte) bool {
	switch alg {
	case "HS256", "HS384", "HS512":
		secret, ok := key.([]byte)
		if !ok {
			return false
		}
		mac := hmac.New(hashFuncForAlg(alg), secret)
		mac.Write(input)
		return hmac.Equal(mac.Sum(nil), sig)

	case "EdDSA":
		pub, ok := key.(ed25519.PublicKey)
		if !ok {
			return false
		}
		return ed25519.Verify(pub, input, sig)

	case "RS256", "RS384", "RS512":
		pub, ok := key.(*rsa.PublicKey)
		if !ok {
			return false
		}
		hAlg := cryptoHashForAlg(alg)
		h := hAlg.New()
		h.Write(input)
		return rsa.VerifyPKCS1v15(pub, hAlg, h.Sum(nil), sig) == nil

	case "PS256":
		pub, ok := key.(*rsa.PublicKey)
		if !ok {
			return false
		}
		h := sha256.Sum256(input)
		return rsa.VerifyPSS(pub, crypto.SHA256, h[:], sig, &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash}) == nil

	case "ES256", "ES384":
		pub, ok := key.(*ecdsa.PublicKey)
		if !ok {
			return false
		}
		size := ecdsaCoordSize(alg)
		if len(sig) != 2*size {
			return false
		}
		if (alg == "ES256" && pub.Curve != elliptic.P256()) || (alg == "ES384" && pub.Curve != elliptic.P384()) {
			return false
		}
		hAlg := cryptoHashForAlg(alg)
		h := hAlg.New()
		h.Write(input)
		r := new(big.Int).SetBytes(sig[:size])
		s := new(big.Int).SetBytes(sig[size:])
		return ecdsa.Verify(pub, h.Sum(nil), r, s)

	default:
		return false
	}
}

func hashFuncForAlg(alg string) func() hash.Hash {
	switch alg {
	case "HS384":
		return sha512.New384
	case "HS512":
		return sha512.New
	default:
		return sha256.New
	}
}

func cryptoHashForAlg(alg string) crypto.Hash {
	switch alg {
	case "RS384", "ES384":
		return crypto.SHA384
	case "RS512":
		return crypto.SHA512
	default:
		return crypto.SHA256
	}
}

func ecdsaCoordSize(alg string) int {
	if alg == "ES384" {
		return 48
	}
	return 32
}

var (
	_ auth.AuthProvider      = (*Provider)(nil)
	_ auth.AccessTokenIssuer = (*Provider)(nil)
)
