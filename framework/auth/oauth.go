package auth

import "context"

// OAuthStateData holds PKCE and anti-CSRF state between Begin and Callback.
type OAuthStateData struct {
	Provider     string
	CodeVerifier string
	Nonce        string
	RedirectURI  string
	Client       ClientContext
}

// OAuthFlowManager handles OIDC/OAuth2 authorization code + PKCE flows.
type OAuthFlowManager interface {
	Begin(ctx context.Context, provider string, redirectURI string, client ClientContext) (authURL string, err error)
	Callback(ctx context.Context, provider, code, state string, client ClientContext) (Principal, error)
}
