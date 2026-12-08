package auth_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/defaults"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/guards/anomaly"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/guards/bruteforce"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/mem"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/providers/apikey"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/providers/jwt"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/providers/oidc"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/providers/session"
	"github.com/ishubhamsingh2e/bourbon/framework/auth"
)

func TestRBACMultiTenantPrecedenceAndCaching(t *testing.T) {
	ctx := context.Background()
	repo := mem.NewRoleRepository()
	repo.Save(auth.Role{
		Name:        "editor",
		TenantID:    "tenant-1",
		Permissions: []auth.Permission{"posts:read"}, // overrides static editor
	})

	cache := mem.NewCacheStore()
	cachedRepo := auth.NewCachedRoleRepository(repo, cache, time.Minute)

	authz := auth.NewAuthorizer(
		auth.WithStaticRole(auth.Role{
			Name:        "editor",
			Permissions: []auth.Permission{"posts:*", "billing:read"},
		}),
		auth.WithRoleRepository(cachedRepo),
	)

	// Tenant-1 overrides "editor" -> loses billing:read and posts:write
	p1 := auth.Principal{ID: "u1", TenantID: "tenant-1", Roles: []string{"editor"}}
	if ok, err := authz.Can(ctx, p1, "posts:read"); err != nil || !ok {
		t.Fatalf("expected posts:read allowed for tenant-1, ok=%v err=%v", ok, err)
	}
	if ok, _ := authz.Can(ctx, p1, "posts:write"); ok {
		t.Fatal("expected tenant-1 dynamic role override to disallow posts:write")
	}

	// Tenant-2 has no override -> inherits static global "editor"
	p2 := auth.Principal{ID: "u2", TenantID: "tenant-2", Roles: []string{"editor"}, Permissions: []auth.Permission{"reports:export"}}
	if ok, _ := authz.CanAll(ctx, p2, "posts:create", "billing:read", "reports:export"); !ok {
		t.Fatal("expected tenant-2 to inherit static editor + direct permission")
	}

	// Verify cache invalidation reflects updated role
	repo.Save(auth.Role{Name: "editor", TenantID: "tenant-1", Permissions: []auth.Permission{"posts:read", "posts:write"}})
	if ok, _ := authz.Can(ctx, p1, "posts:write"); ok {
		t.Fatal("expected cached role before Invalidate")
	}
	_ = cachedRepo.Invalidate(ctx, "tenant-1", "editor")
	if ok, _ := authz.Can(ctx, p1, "posts:write"); !ok {
		t.Fatal("expected updated role after Invalidate")
	}
}

func TestJWTAlgorithmsAndValidation(t *testing.T) {
	ctx := context.Background()
	p := auth.Principal{ID: "usr_1", TenantID: "t1", Roles: []string{"admin"}, AMR: []string{"pwd", "mfa"}}

	// EdDSA
	pubEd, privEd, _ := ed25519.GenerateKey(rand.Reader)
	edProv := jwt.NewEdDSA(privEd, pubEd, jwt.WithIssuer("bourbon"), jwt.WithAudience("api"))
	tok, err := edProv.IssueAccessToken(ctx, p, time.Minute)
	if err != nil {
		t.Fatalf("EdDSA issue failed: %v", err)
	}
	got, err := edProv.Verify(ctx, auth.Credential{Scheme: "bearer", Raw: tok})
	if err != nil || got.ID != "usr_1" || !got.HasAMR("pwd", "mfa") {
		t.Fatalf("EdDSA verify failed: got=%+v err=%v", got, err)
	}

	// RSA RS256
	rsaKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	rsaProv := jwt.New(
		jwt.WithAlgorithm("RS256"),
		jwt.WithSigningKey("k1", rsaKey),
		jwt.WithVerifyKey("k1", &rsaKey.PublicKey),
	)
	rsaTok, err := rsaProv.IssueAccessToken(ctx, p, time.Minute)
	if err != nil {
		t.Fatalf("RS256 issue failed: %v", err)
	}
	if _, err := rsaProv.Verify(ctx, auth.Credential{Scheme: "bearer", Raw: rsaTok}); err != nil {
		t.Fatalf("RS256 verify failed: %v", err)
	}

	// ECDSA ES256
	ecKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ecProv := jwt.New(
		jwt.WithAlgorithm("ES256"),
		jwt.WithSigningKey("ec1", ecKey),
		jwt.WithVerifyKey("ec1", &ecKey.PublicKey),
	)
	ecTok, err := ecProv.IssueAccessToken(ctx, p, time.Minute)
	if err != nil {
		t.Fatalf("ES256 issue failed: %v", err)
	}
	if _, err := ecProv.Verify(ctx, auth.Credential{Scheme: "bearer", Raw: ecTok}); err != nil {
		t.Fatalf("ES256 verify failed: %v", err)
	}

	// Reject alg=none
	noneHeader := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`))
	nonePayload := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"attacker"}`))
	if _, err := edProv.Verify(ctx, auth.Credential{Scheme: "bearer", Raw: noneHeader + "." + nonePayload + "."}); !errors.Is(err, auth.ErrInvalidToken) {
		t.Fatalf("expected ErrInvalidToken for alg=none, got %v", err)
	}
}

func TestSessionAPIKeyAndTokenRotation(t *testing.T) {
	ctx := context.Background()
	events := mem.NewEventRecorder()

	// Session
	sessProv := session.New(session.WithTTL(time.Hour), session.WithTouchThreshold(30*time.Minute))
	rawSess, _, err := sessProv.Create(ctx, auth.Principal{ID: "u1", Roles: []string{"user"}}, auth.ClientContext{IP: "1.2.3.4"})
	if err != nil {
		t.Fatalf("session create failed: %v", err)
	}
	sp, err := sessProv.Verify(ctx, auth.Credential{Scheme: "session", Raw: rawSess})
	if err != nil || sp.ID != "u1" || sp.AuthMethod != "session" {
		t.Fatalf("session verify failed: %+v err=%v", sp, err)
	}
	_ = sessProv.Revoke(ctx, rawSess)
	if _, err := sessProv.Verify(ctx, auth.Credential{Scheme: "session", Raw: rawSess}); err == nil {
		t.Fatal("expected revoked session to fail")
	}

	// API Key
	keyStore := mem.NewAPIKeyStore()
	akProv := apikey.New(apikey.WithStore(keyStore))
	rawKey, secretHash, _ := akProv.GenerateKey("brb_live")
	keyStore.Save(auth.APIKeyRecord{
		ID:          "k1",
		Prefix:      "brb_live",
		SecretHash:  secretHash,
		PrincipalID: "svc_1",
		Roles:       []string{"service"},
	})
	ap, err := akProv.Verify(ctx, auth.Credential{Scheme: "apikey", Raw: rawKey})
	if err != nil || ap.ID != "svc_1" || ap.AuthMethod != "apikey" {
		t.Fatalf("apikey verify failed: %+v err=%v", ap, err)
	}

	// Token Rotation & Reuse Revocation
	famStore := mem.NewTokenFamilyStore()
	jwtIssuer := jwt.NewHMAC([]byte("0123456789abcdef0123456789abcdef"))
	tm := auth.NewTokenManager(
		famStore,
		jwtIssuer,
		auth.WithTokenEventPublisher(events),
		auth.WithBindingPolicy(auth.BindWarn),
	)
	c1 := auth.ClientContext{IP: "10.0.0.1", Subnet: "10.0.0.0/24", Fingerprint: "fp1"}
	pair1, err := tm.Issue(ctx, auth.Principal{ID: "u1", Roles: []string{"member"}}, c1)
	if err != nil {
		t.Fatalf("Issue failed: %v", err)
	}

	pair2, refreshedP, err := tm.Refresh(ctx, pair1.RefreshToken, auth.ClientContext{IP: "10.0.1.1", Subnet: "10.0.1.0/24", Fingerprint: "fp1"})
	if err != nil || refreshedP.ID != "u1" || pair2.RefreshToken == pair1.RefreshToken {
		t.Fatalf("Refresh failed: err=%v p=%+v", err, refreshedP)
	}

	// Replay pair1 -> must trigger ErrTokenReused and revoke family (blocking pair2 too!)
	if _, _, err := tm.Refresh(ctx, pair1.RefreshToken, c1); !errors.Is(err, auth.ErrTokenReused) {
		t.Fatalf("expected ErrTokenReused on replay, got %v", err)
	}
	if _, _, err := tm.Refresh(ctx, pair2.RefreshToken, c1); !errors.Is(err, auth.ErrTokenReused) {
		t.Fatalf("expected family revocation to invalidate pair2, got %v", err)
	}
}

func TestBruteForceAndAnomalyGuardsAndBundle(t *testing.T) {
	ctx := context.Background()
	events := mem.NewEventRecorder()
	bf := bruteforce.New(bruteforce.WithMaxAttempts(2), bruteforce.WithEventPublisher(events))
	anom := anomaly.New(anomaly.WithEventPublisher(events))

	jwtProv := jwt.NewHMAC([]byte("super_secret_key_for_testing_12345"))
	mgr := auth.NewManager(
		auth.WithProvider(jwtProv),
		auth.WithGuard(bf),
		auth.WithGuard(anom),
		auth.WithEventPublisher(events),
	)

	clientA := auth.ClientContext{IP: "198.51.100.10", Subnet: "198.51.100.0/24", Fingerprint: "fp-a"}
	clientB := auth.ClientContext{IP: "203.0.113.99", Subnet: "203.0.113.0/24", Fingerprint: "fp-b"}

	// First valid login records clientA
	tok, _ := jwtProv.IssueAccessToken(ctx, auth.Principal{ID: "u_anom"}, time.Minute)
	if _, err := mgr.Authenticate(ctx, auth.Credential{Scheme: "bearer", Raw: tok, Client: clientA}); err != nil {
		t.Fatalf("first auth failed: %v", err)
	}
	// Login from clientB triggers anomaly metadata flag without blocking
	pB, err := mgr.Authenticate(ctx, auth.Credential{Scheme: "bearer", Raw: tok, Client: clientB})
	if err != nil {
		t.Fatalf("anomaly default should warn without blocking, got %v", err)
	}
	if flagged, _ := pB.Metadata["anomaly_detected"].(bool); !flagged {
		t.Fatal("expected anomaly_detected=true in Metadata")
	}

	// 2 bad attempts from clientA trigger ErrLockedOut on 3rd
	for i := 0; i < 2; i++ {
		_, _ = mgr.Authenticate(ctx, auth.Credential{Scheme: "bearer", Raw: "bad.tok.sig", Client: clientA})
	}
	if _, err := mgr.Authenticate(ctx, auth.Credential{Scheme: "bearer", Raw: tok, Client: clientA}); !errors.Is(err, auth.ErrLockedOut) {
		t.Fatalf("expected ErrLockedOut after 2 failures, got %v", err)
	}

	// Smoke test zero-config Bundle
	bundle := defaults.NewBundle()
	pair, err := bundle.TokenManager.Issue(ctx, auth.Principal{ID: "bundle_u"}, clientA)
	if err != nil {
		t.Fatalf("bundle Issue failed: %v", err)
	}
	bp, err := bundle.Manager.Authenticate(ctx, auth.Credential{Scheme: "bearer", Raw: pair.AccessToken, Client: clientA})
	if err != nil || bp.ID != "bundle_u" {
		t.Fatalf("bundle Authenticate failed: %+v err=%v", bp, err)
	}
}

func TestOIDCPKCEFlow(t *testing.T) {
	ctx := context.Background()
	rsaKey, _ := rsa.GenerateKey(rand.Reader, 2048)

	var srvURL string
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer":                 srvURL,
			"authorization_endpoint": srvURL + "/authorize",
			"token_endpoint":         srvURL + "/token",
			"jwks_uri":               srvURL + "/jwks",
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]any{{
				"kty": "RSA",
				"kid": "oidc-1",
				"n":   base64.RawURLEncoding.EncodeToString(rsaKey.N.Bytes()),
				"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(rsaKey.E)).Bytes()),
			}},
		})
	})
	var expectedNonce string
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.FormValue("code_verifier") == "" {
			http.Error(w, "missing code_verifier", http.StatusBadRequest)
			return
		}
		signer := jwt.New(
			jwt.WithAlgorithm("RS256"),
			jwt.WithSigningKey("oidc-1", rsaKey),
			jwt.WithIssuer(srvURL),
			jwt.WithAudience("client-123"),
		)
		idTok, _ := signer.IssueAccessToken(ctx, auth.Principal{
			ID: "ext_sub_77",
			Metadata: map[string]any{
				"nonce":          expectedNonce,
				"email":          "oidc@example.com",
				"email_verified": true,
			},
		}, time.Minute)
		_ = json.NewEncoder(w).Encode(map[string]string{"id_token": idTok, "access_token": "at_1"})
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL

	mgr := oidc.New(nil, oidc.WithProviderConfig(oidc.ProviderConfig{
		Name:     "mock",
		Issuer:   srvURL,
		ClientID: "client-123",
	}))

	authURL, err := mgr.Begin(ctx, "mock", "https://app.local/cb", auth.ClientContext{IP: "127.0.0.1"})
	if err != nil {
		t.Fatalf("OIDC Begin failed: %v", err)
	}
	parsed, _ := url.Parse(authURL)
	state := parsed.Query().Get("state")
	expectedNonce = parsed.Query().Get("nonce")

	p, err := mgr.Callback(ctx, "mock", "auth-code-1", state, auth.ClientContext{IP: "127.0.0.1"})
	if err != nil || p.ID != "mock:ext_sub_77" {
		t.Fatalf("OIDC Callback failed: p=%+v err=%v", p, err)
	}
	// Replay of same state must fail
	if _, err := mgr.Callback(ctx, "mock", "auth-code-1", state, auth.ClientContext{IP: "127.0.0.1"}); !errors.Is(err, auth.ErrInvalidState) {
		t.Fatalf("expected ErrInvalidState on replay, got %v", err)
	}
}

func TestRequestIDPropagationAndAtomicCacheStore(t *testing.T) {
	ctx := auth.WithRequestID(context.Background(), "req-trace-42")

	events := mem.NewEventRecorder()
	jwtProv := jwt.NewHMAC([]byte("0123456789abcdef0123456789abcdef"))
	mgr := auth.NewManager(
		auth.WithProvider(jwtProv),
		auth.WithEventPublisher(events),
	)

	_, err := mgr.Authenticate(ctx, auth.Credential{
		Scheme: "bearer",
		Raw:    "invalid.token.value",
		Client: auth.ClientContext{IP: "127.0.0.1"},
	})
	if err == nil {
		t.Fatal("expected authentication failure for invalid token")
	}
	recorded := events.Events()
	if len(recorded) == 0 || recorded[0].RequestID != "req-trace-42" {
		t.Fatalf("expected SecurityEvent.RequestID = req-trace-42, got %+v", recorded)
	}

	cache := mem.NewCacheStore()
	_ = cache.Set(ctx, "nonce-1", []byte("val-1"), time.Minute)
	got, err := cache.GetAndDelete(ctx, "nonce-1")
	if err != nil || string(got) != "val-1" {
		t.Fatalf("first GetAndDelete failed: got=%q err=%v", got, err)
	}
	if _, err := cache.GetAndDelete(ctx, "nonce-1"); err == nil {
		t.Fatal("expected second GetAndDelete to return error")
	}
}
