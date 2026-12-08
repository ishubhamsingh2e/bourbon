package bourbon_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ishubhamsingh2e/bourbon/framework/auth"
	authbourbon "github.com/ishubhamsingh2e/bourbon/framework/auth/transport/bourbon"
	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
)

type stubAuthProvider struct {
	tokens map[string]auth.Principal
}

func (s *stubAuthProvider) Name() string               { return "bearer" }
func (s *stubAuthProvider) Supports(scheme string) bool { return scheme == "bearer" }
func (s *stubAuthProvider) Verify(_ context.Context, cred auth.Credential) (auth.Principal, error) {
	p, ok := s.tokens[cred.Raw]
	if !ok {
		return auth.Principal{}, auth.ErrUnauthenticated
	}
	return p, nil
}

func TestBourbonAuthTransportMiddlewares(t *testing.T) {
	adminTok := "admin-tok"
	userTok := "user-tok"
	mgr := auth.NewManager(auth.WithProvider(&stubAuthProvider{
		tokens: map[string]auth.Principal{
			adminTok: {ID: "adm_1", Roles: []string{"admin"}, AMR: []string{"pwd", "mfa"}},
			userTok:  {ID: "usr_1", Roles: []string{"viewer"}, AMR: []string{"pwd"}},
		},
	}))
	authz := auth.NewAuthorizer(auth.WithStaticRole(auth.Role{
		Name:        "admin",
		Permissions: []auth.Permission{"billing:*"},
	}))

	app := router.NewApp()
	app.Router().With(
		authbourbon.RequireAuth(mgr),
		authbourbon.RequireRole("admin"),
		authbourbon.RequirePermission(authz, "billing:refund"),
		authbourbon.RequireAMR("mfa"),
	).Handle("/billing/refund", func(c *core.Context) error {
		if strings.ToUpper(c.Method()) != http.MethodPost {
			return core.NewError(http.StatusMethodNotAllowed, "method not allowed")
		}
		p, _ := auth.PrincipalFromContext(c.Context())
		return c.Text(http.StatusOK, "refunded:"+p.ID)
	})

	// Unauthenticated -> 401
	rec1 := httptest.NewRecorder()
	app.ServeHTTP(rec1, httptest.NewRequest(http.MethodPost, "/billing/refund", nil))
	if rec1.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec1.Code)
	}

	// Viewer -> 403
	req2 := httptest.NewRequest(http.MethodPost, "/billing/refund", nil)
	req2.Header.Set("Authorization", "Bearer "+userTok)
	rec2 := httptest.NewRecorder()
	app.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", rec2.Code)
	}

	// Admin + MFA -> 200
	req3 := httptest.NewRequest(http.MethodPost, "/billing/refund", nil)
	req3.Header.Set("Authorization", "Bearer "+adminTok)
	rec3 := httptest.NewRecorder()
	app.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK || rec3.Body.String() != "refunded:adm_1" {
		t.Fatalf("expected 200 refunded:adm_1, got %d %q", rec3.Code, rec3.Body.String())
	}
}
