package http_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ishubhamsingh2e/bourbon/framework/auth"
	authhttp "github.com/ishubhamsingh2e/bourbon/framework/auth/transport/http"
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

func TestStdHTTPTransportAuthAndTrustedProxy(t *testing.T) {
	tokNoMFA := "no-mfa-tok"
	tokMFA := "mfa-tok"
	mgr := auth.NewManager(auth.WithProvider(&stubAuthProvider{
		tokens: map[string]auth.Principal{
			tokNoMFA: {ID: "u1", Roles: []string{"editor"}, AMR: []string{"pwd"}},
			tokMFA:   {ID: "u1", Roles: []string{"editor"}, AMR: []string{"pwd", "mfa"}},
		},
	}))
	authz := auth.NewAuthorizer(auth.WithStaticRole(auth.Role{
		Name:        "editor",
		Permissions: []auth.Permission{"posts:*"},
	}))

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cc, _ := auth.ClientContextFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(cc.IP))
	})

	protected := authhttp.Authenticate(mgr)(
		authhttp.RequirePermission(authz, "posts:write")(
			authhttp.RequireAMR("mfa")(okHandler),
		),
	)

	// Missing credentials -> 401
	req := httptest.NewRequest(http.MethodGet, "/posts", nil)
	rec := httptest.NewRecorder()
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	// Missing MFA AMR -> 403
	req2 := httptest.NewRequest(http.MethodGet, "/posts", nil)
	req2.Header.Set("Authorization", "Bearer "+tokNoMFA)
	rec2 := httptest.NewRecorder()
	protected.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for missing AMR, got %d", rec2.Code)
	}

	// Untrusted peer spoofing X-Forwarded-For -> must ignore XFF and use RemoteAddr
	req3 := httptest.NewRequest(http.MethodGet, "/posts", nil)
	req3.RemoteAddr = "198.51.100.5:1234"
	req3.Header.Set("Authorization", "Bearer "+tokMFA)
	req3.Header.Set("X-Forwarded-For", "1.2.3.4")
	rec3 := httptest.NewRecorder()
	protected.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK || rec3.Body.String() != "198.51.100.5" {
		t.Fatalf("expected 200 with peer IP 198.51.100.5, got %d %q", rec3.Code, rec3.Body.String())
	}

	// Trusted proxy peer -> honors X-Forwarded-For
	trustedProtected := authhttp.Authenticate(mgr, authhttp.WithClientContextExtractor(func(r *http.Request) auth.ClientContext {
		return authhttp.ExtractClientContext(r, authhttp.WithTrustedProxyCIDRs("10.0.0.0/8"))
	}))(okHandler)
	req4 := httptest.NewRequest(http.MethodGet, "/posts", nil)
	req4.RemoteAddr = "10.0.0.5:1234"
	req4.Header.Set("Authorization", "Bearer "+tokMFA)
	req4.Header.Set("X-Forwarded-For", "203.0.113.7")
	rec4 := httptest.NewRecorder()
	trustedProtected.ServeHTTP(rec4, req4)
	if rec4.Code != http.StatusOK || rec4.Body.String() != "203.0.113.7" {
		t.Fatalf("expected 200 with forwarded IP 203.0.113.7, got %d %q", rec4.Code, rec4.Body.String())
	}

	// Cookie helper check
	ckRec := httptest.NewRecorder()
	authhttp.SetHostCookie(ckRec, "tok123", authhttp.DefaultCookieConfig())
	cookies := ckRec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "__Host-bourbon_session" || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].Path != "/" {
		t.Fatalf("unexpected __Host- cookie attributes: %+v", cookies)
	}
}
