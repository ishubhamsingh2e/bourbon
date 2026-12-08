package http

import (
	"net/http"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/auth/transport/internal"
)

// CookieConfig configures session cookie attributes (defaulting to __Host- prefix hardened settings).
type CookieConfig struct {
	Name             string
	Path             string
	MaxAge           time.Duration
	SameSite         http.SameSite
	AllowInsecureDev bool
}

// DefaultCookieConfig returns hardened __Host- cookie defaults.
func DefaultCookieConfig(name ...string) CookieConfig {
	n := "__Host-bourbon_session"
	if len(name) > 0 && name[0] != "" {
		n = name[0]
	}
	return CookieConfig{
		Name:     n,
		Path:     "/",
		MaxAge:   24 * time.Hour,
		SameSite: http.SameSiteLaxMode,
	}
}

// SetHostCookie writes a hardened session cookie (enforcing Path=/, HttpOnly=true, Secure=true unless AllowInsecureDev).
func SetHostCookie(w http.ResponseWriter, value string, cfg CookieConfig) {
	name, path, sameSite := internal.NormalizeCookie(cfg.Name, cfg.Path, cfg.SameSite)
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		MaxAge:   int(cfg.MaxAge.Seconds()),
		Secure:   !cfg.AllowInsecureDev,
		HttpOnly: true,
		SameSite: sameSite,
	})
}

// ClearHostCookie expires the named cookie immediately.
func ClearHostCookie(w http.ResponseWriter, cfg CookieConfig) {
	name, path, _ := internal.NormalizeCookie(cfg.Name, cfg.Path, cfg.SameSite)
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     path,
		MaxAge:   -1,
		Secure:   !cfg.AllowInsecureDev,
		HttpOnly: true,
	})
}
