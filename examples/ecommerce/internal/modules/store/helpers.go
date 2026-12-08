package store

import (
	"encoding/json"
	"net/http"

	authsession "github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/providers/session"
	"github.com/ishubhamsingh2e/bourbon/framework/auth"
	authbourbon "github.com/ishubhamsingh2e/bourbon/framework/auth/transport/bourbon"
	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/session"
)

const cartSessionKey = "cart_items"

// Auth groups authentication, session, authorization, and cookie configuration for store handlers.
type Auth struct {
	Manager    *auth.AuthManager
	Sessions   *authsession.Provider
	Authorizer auth.Authorizer
	Hasher     auth.PasswordHasher
	Cookie     authbourbon.CookieConfig
}

// CurrentPrincipal inspects context first and falls back to the auth.AuthManager session provider.
func CurrentPrincipal(c *core.Context, a *Auth) (auth.Principal, bool) {
	if p, ok := auth.PrincipalFromContext(c.Context()); ok {
		return p, true
	}
	if a == nil || a.Manager == nil {
		return auth.Principal{}, false
	}
	tok := c.Cookie(a.Cookie.Name)
	if tok == "" {
		return auth.Principal{}, false
	}
	client := authbourbon.ExtractClientContext(c)
	p, err := a.Manager.Authenticate(c.Context(), auth.Credential{
		Scheme: "session",
		Raw:    tok,
		Client: client,
	})
	if err != nil {
		return auth.Principal{}, false
	}
	c.WithContext(auth.WithPrincipal(c.Context(), p))
	return p, true
}

// RequireSSRAuth redirects unauthenticated browser requests to /login.
func RequireSSRAuth(a *Auth) core.HTTPMiddleware {
	return core.Middleware(func(c *core.Context, next core.HandlerFunc) error {
		if _, ok := CurrentPrincipal(c, a); !ok {
			return c.Redirect(http.StatusSeeOther, "/login")
		}
		return next(c)
	})
}

func loadCart(c *core.Context) map[string]int {
	cart := make(map[string]int)
	sess := session.FromContext(c.Context())
	if sess == nil {
		return cart
	}
	raw, ok := sess.Get(cartSessionKey)
	if !ok || raw == nil {
		return cart
	}
	switch v := raw.(type) {
	case string:
		_ = json.Unmarshal([]byte(v), &cart)
	case map[string]int:
		for k, qty := range v {
			cart[k] = qty
		}
	}
	return cart
}

func saveCart(c *core.Context, cart map[string]int) {
	sess := session.FromContext(c.Context())
	if sess == nil {
		return
	}
	data, _ := json.Marshal(cart)
	sess.Set(cartSessionKey, string(data))
}

func cartItemCount(c *core.Context) int {
	total := 0
	for _, qty := range loadCart(c) {
		if qty > 0 {
			total += qty
		}
	}
	return total
}

func baseViewData(c *core.Context, a *Auth, title string) map[string]any {
	data := map[string]any{
		"PageTitle": title,
		"CartCount": cartItemCount(c),
	}
	if p, ok := CurrentPrincipal(c, a); ok {
		name := p.ID
		if p.Metadata != nil {
			if n, ok := p.Metadata["name"].(string); ok && n != "" {
				name = n
			}
		}
		data["UserName"] = name
		data["IsAuthenticated"] = true
		data["IsAdmin"] = p.HasRole("admin")
	}
	return data
}
