package auth

// OAuthStateData holds PKCE and anti-CSRF state between Begin and Callback.
type OAuthStateData struct {
	Provider     string
	CodeVerifier string
	Nonce        string
	RedirectURI  string
	Client       ClientContext
}
