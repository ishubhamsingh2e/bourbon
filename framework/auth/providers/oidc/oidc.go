// Package oidc provides a pure Go stdlib OAuth2/OIDC authorization code + PKCE
// and JWKS ID-token verification manager implementing auth.OAuthFlowManager.
package oidc

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/auth"
	"github.com/ishubhamsingh2e/bourbon/framework/auth/mem"
	"github.com/ishubhamsingh2e/bourbon/framework/auth/providers/jwt"
)

// ProviderConfig defines endpoints and client credentials for an OIDC/OAuth2 provider.
type ProviderConfig struct {
	Name         string
	Issuer       string // Used for OIDC Discovery (.well-known/openid-configuration) and iss validation
	ClientID     string
	ClientSecret string
	Scopes       []string
	AuthURL      string // Optional manual override (skips discovery when AuthURL/TokenURL/JWKSURL are set)
	TokenURL     string
	JWKSURL      string
	UserInfoURL  string
}

type discoveryDoc struct {
	Issuer      string `json:"issuer"`
	AuthURL     string `json:"authorization_endpoint"`
	TokenURL    string `json:"token_endpoint"`
	JWKSURL     string `json:"jwks_uri"`
	UserInfoURL string `json:"userinfo_endpoint"`
}

type jwksCacheEntry struct {
	keys      map[string]any
	fetchedAt time.Time
}

// Option configures Manager.
type Option func(*Manager)

// Manager implements auth.OAuthFlowManager using pure Go stdlib HTTP and crypto.
type Manager struct {
	mu        sync.RWMutex
	providers map[string]ProviderConfig
	discovery map[string]discoveryDoc
	jwks      map[string]jwksCacheEntry
	cache     auth.CacheStore
	mapper    auth.IdentityMapper
	httpDoer  auth.HTTPDoer
	clock     auth.Clock
	idGen     auth.IDGenerator
	stateTTL  time.Duration
	jwksTTL   time.Duration
}

// New constructs an OIDC OAuthFlowManager with native stdlib/in-memory defaults.
func New(mapper auth.IdentityMapper, opts ...Option) *Manager {
	m := &Manager{
		providers: make(map[string]ProviderConfig),
		discovery: make(map[string]discoveryDoc),
		jwks:      make(map[string]jwksCacheEntry),
		mapper:    mapper,
		httpDoer:  auth.DefaultHTTPClient(),
		clock:     auth.DefaultClock,
		idGen:     auth.DefaultIDGenerator,
		stateTTL:  10 * time.Minute,
		jwksTTL:   15 * time.Minute,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}
	if m.cache == nil {
		m.cache = mem.NewCacheStore(m.clock)
	}
	if m.mapper == nil {
		m.mapper = defaultIdentityMapper{}
	}
	return m
}

// WithProviderConfig registers a named OIDC provider configuration.
func WithProviderConfig(cfg ProviderConfig) Option {
	return func(m *Manager) {
		if cfg.Name != "" {
			m.providers[cfg.Name] = cfg
		}
	}
}

// WithCacheStore overrides the CacheStore used for OAuthStateData (defaults to mem.CacheStore).
func WithCacheStore(c auth.CacheStore) Option {
	return func(m *Manager) { m.cache = c }
}

// WithHTTPClient overrides the HTTPDoer used for discovery, JWKS, and token exchange.
func WithHTTPClient(client auth.HTTPDoer) Option {
	return func(m *Manager) {
		if client != nil {
			m.httpDoer = client
		}
	}
}

// WithClock overrides the clock used for JWKS TTL and ID token validation.
func WithClock(clk auth.Clock) Option {
	return func(m *Manager) {
		if clk != nil {
			m.clock = clk
		}
	}
}

// WithIDGenerator overrides PKCE verifier, state, and nonce generation.
func WithIDGenerator(gen auth.IDGenerator) Option {
	return func(m *Manager) {
		if gen != nil {
			m.idGen = gen
		}
	}
}

// WithStateTTL sets how long OAuthStateData lives between Begin and Callback (default 10m).
func WithStateTTL(d time.Duration) Option {
	return func(m *Manager) {
		if d > 0 {
			m.stateTTL = d
		}
	}
}

// Begin generates PKCE S256 verifier, state, and nonce, persists OAuthStateData in CacheStore, and returns the auth URL.
func (m *Manager) Begin(ctx context.Context, provider, redirectURI string, client auth.ClientContext) (string, error) {
	cfg, doc, err := m.resolveProvider(ctx, provider)
	if err != nil {
		return "", err
	}

	state, err := m.idGen()
	if err != nil {
		return "", err
	}
	verifier, err := m.idGen()
	if err != nil {
		return "", err
	}
	nonce, err := m.idGen()
	if err != nil {
		return "", err
	}

	stateData := auth.OAuthStateData{
		Provider:     provider,
		CodeVerifier: verifier,
		Nonce:        nonce,
		RedirectURI:  redirectURI,
		Client:       client,
	}
	rawState, err := json.Marshal(stateData)
	if err != nil {
		return "", err
	}
	if err := m.cache.Set(ctx, "auth:oauth:"+state, rawState, m.stateTTL); err != nil {
		return "", err
	}

	challengeSum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(challengeSum[:])

	scopes := cfg.Scopes
	if len(scopes) == 0 {
		scopes = []string{"openid", "profile", "email"}
	}

	u, err := url.Parse(doc.AuthURL)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", cfg.ClientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("scope", strings.Join(scopes, " "))
	q.Set("state", state)
	q.Set("nonce", nonce)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// Callback validates state, exchanges the authorization code with PKCE, verifies the ID token via JWKS,
// and resolves the host Principal via IdentityMapper.
func (m *Manager) Callback(ctx context.Context, provider, code, state string, client auth.ClientContext) (auth.Principal, error) {
	if code == "" || state == "" {
		return auth.Principal{}, auth.ErrInvalidState
	}

	stateKey := "auth:oauth:" + state
	var rawState []byte
	var err error
	if atomicCache, ok := m.cache.(auth.AtomicCacheStore); ok {
		rawState, err = atomicCache.GetAndDelete(ctx, stateKey)
	} else {
		rawState, err = m.cache.Get(ctx, stateKey)
		_ = m.cache.Delete(ctx, stateKey)
	}
	if err != nil {
		return auth.Principal{}, auth.ErrInvalidState
	}

	var stateData auth.OAuthStateData
	if err := json.Unmarshal(rawState, &stateData); err != nil || stateData.Provider != provider {
		return auth.Principal{}, auth.ErrInvalidState
	}

	cfg, doc, err := m.resolveProvider(ctx, provider)
	if err != nil {
		return auth.Principal{}, err
	}

	tokResp, err := m.exchangeCode(ctx, cfg, doc.TokenURL, code, stateData.RedirectURI, stateData.CodeVerifier)
	if err != nil {
		return auth.Principal{}, err
	}

	var claims map[string]any
	if tokResp.IDToken != "" && doc.JWKSURL != "" {
		claims, err = m.verifyIDToken(ctx, provider, doc.Issuer, cfg.ClientID, doc.JWKSURL, tokResp.IDToken, stateData.Nonce)
		if err != nil {
			return auth.Principal{}, err
		}
	} else if doc.UserInfoURL != "" && tokResp.AccessToken != "" {
		claims, err = m.fetchUserInfo(ctx, doc.UserInfoURL, tokResp.AccessToken)
		if err != nil {
			return auth.Principal{}, err
		}
	} else {
		return auth.Principal{}, auth.ErrInvalidToken
	}

	sub, _ := claims["sub"].(string)
	if sub == "" {
		sub = fmt.Sprint(claims["id"])
	}
	email, _ := claims["email"].(string)
	verified, _ := claims["email_verified"].(bool)

	p, err := m.mapper.ResolvePrincipal(ctx, auth.ExternalIdentity{
		Provider:      provider,
		Subject:       sub,
		Email:         email,
		EmailVerified: verified,
		RawClaims:     claims,
	})
	if err != nil {
		return auth.Principal{}, err
	}
	if p.AuthMethod == "" {
		p.AuthMethod = "oidc"
	}
	return p, nil
}

func (m *Manager) resolveProvider(ctx context.Context, name string) (ProviderConfig, discoveryDoc, error) {
	m.mu.RLock()
	cfg, ok := m.providers[name]
	doc, hasDoc := m.discovery[name]
	m.mu.RUnlock()
	if !ok {
		return ProviderConfig{}, discoveryDoc{}, auth.ErrProviderNotFound
	}
	if cfg.AuthURL != "" && cfg.TokenURL != "" {
		return cfg, discoveryDoc{
			Issuer:      cfg.Issuer,
			AuthURL:     cfg.AuthURL,
			TokenURL:    cfg.TokenURL,
			JWKSURL:     cfg.JWKSURL,
			UserInfoURL: cfg.UserInfoURL,
		}, nil
	}
	if hasDoc {
		return cfg, doc, nil
	}

	discURL := strings.TrimRight(cfg.Issuer, "/") + "/.well-known/openid-configuration"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, discURL, nil)
	if err != nil {
		return ProviderConfig{}, discoveryDoc{}, err
	}
	resp, err := m.httpDoer.Do(req)
	if err != nil {
		return ProviderConfig{}, discoveryDoc{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ProviderConfig{}, discoveryDoc{}, fmt.Errorf("oidc: discovery returned %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc); err != nil {
		return ProviderConfig{}, discoveryDoc{}, err
	}
	m.mu.Lock()
	m.discovery[name] = doc
	m.mu.Unlock()
	return cfg, doc, nil
}

type tokenExchangeResp struct {
	AccessToken string `json:"access_token"`
	IDToken     string `json:"id_token"`
	TokenType   string `json:"token_type"`
}

func (m *Manager) exchangeCode(ctx context.Context, cfg ProviderConfig, tokenURL, code, redirectURI, verifier string) (tokenExchangeResp, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"client_id":     {cfg.ClientID},
		"code_verifier": {verifier},
	}
	if cfg.ClientSecret != "" {
		form.Set("client_secret", cfg.ClientSecret)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return tokenExchangeResp{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := m.httpDoer.Do(req)
	if err != nil {
		return tokenExchangeResp{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return tokenExchangeResp{}, fmt.Errorf("oidc: token endpoint returned %d", resp.StatusCode)
	}
	var out tokenExchangeResp
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return tokenExchangeResp{}, err
	}
	return out, nil
}

func (m *Manager) verifyIDToken(ctx context.Context, provider, issuer, clientID, jwksURL, idToken, expectedNonce string) (map[string]any, error) {
	parts := strings.Split(idToken, ".")
	if len(parts) != 3 {
		return nil, auth.ErrInvalidToken
	}
	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, auth.ErrInvalidToken
	}
	var hdr struct {
		KID string `json:"kid"`
		Alg string `json:"alg"`
	}
	if err := json.Unmarshal(hdrBytes, &hdr); err != nil {
		return nil, auth.ErrInvalidToken
	}

	keys, err := m.getJWKS(ctx, provider, jwksURL, false)
	if err != nil {
		return nil, err
	}
	key, ok := keys[hdr.KID]
	if !ok && hdr.KID != "" {
		keys, err = m.getJWKS(ctx, provider, jwksURL, true)
		if err != nil {
			return nil, err
		}
		key, ok = keys[hdr.KID]
	}
	if !ok {
		return nil, auth.ErrInvalidToken
	}

	var captured map[string]any
	verifier := jwt.New(
		jwt.WithAllowedAlgorithms("RS256", "RS384", "RS512", "PS256", "ES256", "ES384", "EdDSA"),
		jwt.WithVerifyKey(hdr.KID, key),
		jwt.WithIssuer(issuer),
		jwt.WithAudience(clientID),
		jwt.WithClock(m.clock),
		jwt.WithClaimsMapper(func(c map[string]any) (auth.Principal, error) {
			captured = c
			return auth.Principal{}, nil
		}),
	)
	if _, err := verifier.Verify(ctx, auth.Credential{Scheme: "bearer", Raw: idToken}); err != nil {
		return nil, err
	}
	if expectedNonce != "" {
		if nonce, _ := captured["nonce"].(string); nonce != expectedNonce {
			return nil, auth.ErrInvalidState
		}
	}
	return captured, nil
}

func (m *Manager) getJWKS(ctx context.Context, provider, jwksURL string, forceRefresh bool) (map[string]any, error) {
	now := m.clock()
	if !forceRefresh {
		m.mu.RLock()
		entry, ok := m.jwks[provider]
		m.mu.RUnlock()
		if ok && now.Sub(entry.fetchedAt) < m.jwksTTL {
			return entry.keys, nil
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, jwksURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := m.httpDoer.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("oidc: jwks returned %d", resp.StatusCode)
	}

	var raw struct {
		Keys []json.RawMessage `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&raw); err != nil {
		return nil, err
	}

	parsed := make(map[string]any, len(raw.Keys))
	for _, kRaw := range raw.Keys {
		kid, pub, err := parseJWK(kRaw)
		if err == nil && kid != "" {
			parsed[kid] = pub
		}
	}

	m.mu.Lock()
	m.jwks[provider] = jwksCacheEntry{keys: parsed, fetchedAt: now}
	m.mu.Unlock()
	return parsed, nil
}

func parseJWK(raw json.RawMessage) (string, any, error) {
	var jwk struct {
		Kty string `json:"kty"`
		Kid string `json:"kid"`
		Crv string `json:"crv"`
		N   string `json:"n"`
		E   string `json:"e"`
		X   string `json:"x"`
		Y   string `json:"y"`
	}
	if err := json.Unmarshal(raw, &jwk); err != nil {
		return "", nil, err
	}
	switch jwk.Kty {
	case "RSA":
		nBytes, err := base64.RawURLEncoding.DecodeString(jwk.N)
		if err != nil {
			return "", nil, err
		}
		eBytes, err := base64.RawURLEncoding.DecodeString(jwk.E)
		if err != nil {
			return "", nil, err
		}
		e := int(new(big.Int).SetBytes(eBytes).Int64())
		return jwk.Kid, &rsa.PublicKey{N: new(big.Int).SetBytes(nBytes), E: e}, nil
	case "EC":
		xBytes, err := base64.RawURLEncoding.DecodeString(jwk.X)
		if err != nil {
			return "", nil, err
		}
		yBytes, err := base64.RawURLEncoding.DecodeString(jwk.Y)
		if err != nil {
			return "", nil, err
		}
		curve := elliptic.P256()
		if jwk.Crv == "P-384" {
			curve = elliptic.P384()
		}
		return jwk.Kid, &ecdsa.PublicKey{
			Curve: curve,
			X:     new(big.Int).SetBytes(xBytes),
			Y:     new(big.Int).SetBytes(yBytes),
		}, nil
	case "OKP":
		if jwk.Crv != "Ed25519" {
			return "", nil, errors.New("oidc: unsupported OKP curve")
		}
		xBytes, err := base64.RawURLEncoding.DecodeString(jwk.X)
		if err != nil {
			return "", nil, err
		}
		return jwk.Kid, ed25519.PublicKey(xBytes), nil
	default:
		return "", nil, errors.New("oidc: unsupported jwk kty")
	}
}

func (m *Manager) fetchUserInfo(ctx context.Context, userInfoURL, accessToken string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, userInfoURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := m.httpDoer.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("oidc: userinfo returned %d", resp.StatusCode)
	}
	var claims map[string]any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&claims); err != nil {
		return nil, err
	}
	return claims, nil
}

type defaultIdentityMapper struct{}

func (defaultIdentityMapper) ResolvePrincipal(_ context.Context, ext auth.ExternalIdentity) (auth.Principal, error) {
	return auth.Principal{
		ID:         ext.Provider + ":" + ext.Subject,
		AuthMethod: "oidc",
		Metadata: map[string]any{
			"provider":       ext.Provider,
			"email":          ext.Email,
			"email_verified": ext.EmailVerified,
		},
	}, nil
}

var _ auth.OAuthFlowManager = (*Manager)(nil)
