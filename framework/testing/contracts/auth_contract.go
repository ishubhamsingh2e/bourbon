package contracts

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/auth"
	"github.com/ishubhamsingh2e/bourbon/framework/core"
)

// VerifyAuthProviderContract executes a standard compliance test suite against any auth.AuthProvider.
func VerifyAuthProviderContract(t *testing.T, provider auth.AuthProvider, scheme string, validCred, invalidCred auth.Credential) {
	t.Helper()
	ctx := context.Background()

	t.Run("Supports_Scheme", func(t *testing.T) {
		if provider.Name() == "" {
			t.Fatal("expected non-empty provider Name()")
		}
		if !provider.Supports(scheme) {
			t.Fatalf("expected provider %q to support scheme %q", provider.Name(), scheme)
		}
	})

	t.Run("Valid_Credential", func(t *testing.T) {
		p, err := provider.Verify(ctx, validCred)
		if err != nil {
			t.Fatalf("Verify valid credential failed: %v", err)
		}
		if p.ID == "" {
			t.Fatal("expected non-empty Principal.ID")
		}
	})

	t.Run("Invalid_Credential_Rejection", func(t *testing.T) {
		if _, err := provider.Verify(ctx, invalidCred); err == nil {
			t.Fatal("expected error on invalid credential, got nil")
		}
	})
}

// VerifyAccessTokenIssuerContract verifies issuing and verifying access tokens.
func VerifyAccessTokenIssuerContract(t *testing.T, issuer auth.AccessTokenIssuer, verifier auth.AuthProvider) {
	t.Helper()
	ctx := context.Background()
	p := auth.Principal{
		ID:          "contract_user",
		TenantID:    "acme",
		Roles:       []string{"admin", "billing"},
		Permissions: []auth.Permission{"invoices:read"},
		AMR:         []string{"pwd"},
	}

	tok, err := issuer.IssueAccessToken(ctx, p, 5*time.Minute)
	if err != nil {
		t.Fatalf("IssueAccessToken failed: %v", err)
	}
	if tok == "" {
		t.Fatal("expected non-empty token string")
	}

	got, err := verifier.Verify(ctx, auth.Credential{Scheme: "bearer", Raw: tok})
	if err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	if got.ID != p.ID || !got.HasRole("admin") {
		t.Fatalf("verified principal mismatch: %+v", got)
	}

	if _, err := verifier.Verify(ctx, auth.Credential{Scheme: "bearer", Raw: tok + "_tampered"}); err == nil {
		t.Fatal("expected error on tampered token")
	}
}

// VerifyTokenManagerContract verifies issue, rotation, and reuse family revocation.
func VerifyTokenManagerContract(t *testing.T, tm auth.TokenManager) {
	t.Helper()
	ctx := context.Background()
	client := auth.ClientContext{IP: "192.0.2.10", Subnet: "192.0.2.0/24", Fingerprint: "fp_contract"}
	p := auth.Principal{ID: "tm_user", Roles: []string{"user"}}

	pair1, err := tm.Issue(ctx, p, client)
	if err != nil {
		t.Fatalf("Issue failed: %v", err)
	}
	if pair1.AccessToken == "" || pair1.RefreshToken == "" {
		t.Fatal("expected non-empty access and refresh tokens")
	}

	pair2, refreshedP, err := tm.Refresh(ctx, pair1.RefreshToken, client)
	if err != nil || refreshedP.ID != p.ID || pair2.RefreshToken == pair1.RefreshToken {
		t.Fatalf("Refresh failed: err=%v p=%+v", err, refreshedP)
	}

	if _, _, err := tm.Refresh(ctx, pair1.RefreshToken, client); !errors.Is(err, auth.ErrTokenReused) {
		t.Fatalf("expected ErrTokenReused on replay, got %v", err)
	}
}

// VerifyHTTPDriverContract verifies core.HTTPDriver server lifecycle and request/response handling.
func VerifyHTTPDriverContract(t *testing.T, driver core.HTTPDriver) {
	t.Helper()
	app := core.New(core.WithHTTPDriver(driver))
	app.Router().Handle("/hello/{name}", func(c *core.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"hello": c.Param("name")})
	})

	srv, err := driver.Open(app.ServeTransport, core.ServerConfig{Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatalf("HTTPDriver.Open failed: %v", err)
	}
	if srv == nil {
		t.Fatal("expected non-nil core.Server")
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/hello/world", nil)
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
}
