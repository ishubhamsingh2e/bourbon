package store

import (
	"net/http"
	"strings"
	"time"

	"ecommerce/internal/platform"

	"github.com/ishubhamsingh2e/bourbon/framework/auth"
	authbourbon "github.com/ishubhamsingh2e/bourbon/framework/auth/transport/bourbon"
	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/repository"
	"github.com/ishubhamsingh2e/bourbon/framework/validation"
)

// AuthHandler serves login, registration, and logout flows backed by SessionGuard.
type AuthHandler struct {
	plat *platform.Container
}

// NewAuthHandler constructs an AuthHandler.
func NewAuthHandler(plat *platform.Container) *AuthHandler {
	return &AuthHandler{plat: plat}
}

var registerSchema = validation.New().
	Field("name", validation.Required(), validation.MinLength(2), validation.MaxLength(120)).
	Field("email", validation.Required(), validation.Email()).
	Field("password", validation.Required(), validation.MinLength(6))

// LoginPage renders the sign-in form.
func (h *AuthHandler) LoginPage(c *core.Context) error {
	return c.View(http.StatusOK, "auth/login.html", baseViewData(c, h.plat, "Login - Bourbon Shop"))
}

// Login verifies email/password and stores the signed-in Principal via auth/providers/session.
func (h *AuthHandler) Login(c *core.Context) error {
	email := strings.ToLower(strings.TrimSpace(c.FormValue("email")))
	password := c.FormValue("password")

	users, err := repository.Query[User]().WhereEq("email", email).Limit(1).Get(c.Context())
	if err != nil || len(users) == 0 {
		data := baseViewData(c, h.plat, "Login - Bourbon Shop")
		data["Error"] = "Invalid email or password."
		data["Email"] = email
		return c.View(http.StatusUnauthorized, "auth/login.html", data)
	}

	user := users[0]
	ok, verifyErr := h.plat.Hasher.Verify(password, user.PasswordHash)
	if verifyErr != nil || !ok {
		data := baseViewData(c, h.plat, "Login - Bourbon Shop")
		data["Error"] = "Invalid email or password."
		data["Email"] = email
		return c.View(http.StatusUnauthorized, "auth/login.html", data)
	}

	h.establishSession(c, user)
	return c.Redirect(http.StatusSeeOther, "/")
}

// RegisterPage renders the account registration form.
func (h *AuthHandler) RegisterPage(c *core.Context) error {
	return c.View(http.StatusOK, "auth/register.html", baseViewData(c, h.plat, "Register - Bourbon Shop"))
}

// Register creates a new customer account, hashes their password, and starts a session.
func (h *AuthHandler) Register(c *core.Context) error {
	name := strings.TrimSpace(c.FormValue("name"))
	email := strings.ToLower(strings.TrimSpace(c.FormValue("email")))
	password := c.FormValue("password")

	if err := registerSchema.Validate(map[string]any{
		"name":     name,
		"email":    email,
		"password": password,
	}); err != nil {
		data := baseViewData(c, h.plat, "Register - Bourbon Shop")
		data["Error"] = "Provide a name, valid email, and password (min 6 characters)."
		data["Name"] = name
		data["Email"] = email
		return c.View(http.StatusUnprocessableEntity, "auth/register.html", data)
	}

	count, err := repository.Query[User]().WhereEq("email", email).Count(c.Context())
	if err != nil {
		return err
	}
	if count > 0 {
		data := baseViewData(c, h.plat, "Register - Bourbon Shop")
		data["Error"] = "An account with that email already exists."
		data["Name"] = name
		data["Email"] = email
		return c.View(http.StatusConflict, "auth/register.html", data)
	}

	hash, err := h.plat.Hasher.Hash(password)
	if err != nil {
		return err
	}

	now := time.Now().UTC()
	user := User{
		ID:           newID(),
		Name:         name,
		Email:        email,
		PasswordHash: hash,
		Role:         "customer",
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := repository.Create(c.Context(), &user); err != nil {
		return err
	}

	h.establishSession(c, user)
	return c.Redirect(http.StatusSeeOther, "/")
}

// Logout revokes the active auth session and clears its cookie.
func (h *AuthHandler) Logout(c *core.Context) error {
	if tok := c.Cookie(h.plat.AuthCookie.Name); tok != "" {
		_ = h.plat.SessionAuth.Revoke(c.Context(), tok)
	}
	authbourbon.ClearHostCookie(c, h.plat.AuthCookie)
	return c.Redirect(http.StatusSeeOther, "/")
}

func (h *AuthHandler) establishSession(c *core.Context, user User) {
	principal := auth.Principal{
		ID:         user.ID,
		Roles:      []string{user.Role},
		AuthMethod: "session",
		AMR:        []string{"pwd"},
		Metadata: map[string]any{
			"name":  user.Name,
			"email": user.Email,
		},
	}
	client := authbourbon.ExtractClientContext(c)
	rawToken, _, err := h.plat.SessionAuth.Create(c.Context(), principal, client)
	if err != nil {
		return
	}
	authbourbon.SetHostCookie(c, rawToken, h.plat.AuthCookie)
}
