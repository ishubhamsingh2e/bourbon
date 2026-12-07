package router

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/session"
)

// CORSOptions configures cross-origin resource sharing headers and behavior.
type CORSOptions struct {
	AllowOrigins     []string
	AllowMethods     []string
	AllowHeaders     []string
	ExposeHeaders    []string
	AllowCredentials bool
	MaxAge           int
}

// DefaultCORSOptions provides sensible, secure CORS defaults.
// AllowCredentials defaults to false when AllowOrigins is wildcard "*".
func DefaultCORSOptions() CORSOptions {
	return CORSOptions{
		AllowOrigins:     []string{"*"},
		AllowMethods:     []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodHead, http.MethodOptions},
		AllowHeaders:     []string{"Origin", "Content-Type", "Accept", "Authorization", "X-Request-ID"},
		AllowCredentials: false,
		MaxAge:           86400,
	}
}

// CORS returns a middleware configuring CORS headers and handling preflight OPTIONS requests.
func CORS(options ...CORSOptions) CoreMiddleware {
	opts := DefaultCORSOptions()
	if len(options) > 0 {
		opts = options[0]
	}

	allowMethods := strings.Join(opts.AllowMethods, ", ")
	allowHeaders := strings.Join(opts.AllowHeaders, ", ")
	exposeHeaders := strings.Join(opts.ExposeHeaders, ", ")

	return func(next core.HandlerFunc) core.HandlerFunc {
		return func(c *core.Context) error {
			origin := c.Header("Origin")

			allowedOrigin := ""
			for _, o := range opts.AllowOrigins {
				if o == "*" || o == origin {
					allowedOrigin = o
					break
				}
			}

			if allowedOrigin != "" {
				c.SetHeader("Access-Control-Allow-Origin", allowedOrigin)

				if opts.AllowCredentials && allowedOrigin != "*" {
					c.SetHeader("Access-Control-Allow-Credentials", "true")
				}

				if exposeHeaders != "" {
					c.SetHeader("Access-Control-Expose-Headers", exposeHeaders)
				}
			}

			if c.Method() == http.MethodOptions {
				c.SetHeader("Access-Control-Allow-Methods", allowMethods)
				if allowHeaders != "" {
					c.SetHeader("Access-Control-Allow-Headers", allowHeaders)
				}
				if opts.MaxAge > 0 {
					c.SetHeader("Access-Control-Max-Age", strconv.Itoa(opts.MaxAge))
				}
				return c.NoContent(http.StatusNoContent)
			}

			return next(c)
		}
	}
}

// CSRFOptions configures the double-submit cookie CSRF defense middleware.
type CSRFOptions struct {
	CookieName   string
	HeaderName   string
	FormField    string
	CookiePath   string
	CookieDomain string
	MaxAge       time.Duration
	Secure       bool
	HttpOnly     bool
	SameSite     http.SameSite
	// HMACSecret optionally binds CSRF tokens to the active session ID via HMAC-SHA256.
	HMACSecret []byte
}

// DefaultCSRFOptions provides secure defaults for CSRF protection.
func DefaultCSRFOptions() CSRFOptions {
	return CSRFOptions{
		CookieName: "bourbon_csrf",
		HeaderName: "X-CSRF-Token",
		FormField:  "_csrf",
		CookiePath: "/",
		MaxAge:     24 * time.Hour,
		Secure:     false,
		HttpOnly:   false,
		SameSite:   http.SameSiteLaxMode,
	}
}

func generateCSRFToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func signCSRFToken(nonce, sessionID string, secret []byte) string {
	if len(secret) == 0 || sessionID == "" {
		return nonce
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(nonce + ":" + sessionID))
	return nonce + "." + hex.EncodeToString(mac.Sum(nil))
}

func verifyCSRFToken(submitted, cookieToken, sessionID string, secret []byte) bool {
	if submitted == "" || subtle.ConstantTimeCompare([]byte(submitted), []byte(cookieToken)) != 1 {
		return false
	}
	if len(secret) == 0 || sessionID == "" {
		return true
	}
	nonce, sig, ok := strings.Cut(submitted, ".")
	if !ok || nonce == "" || sig == "" {
		return false
	}
	expected := signCSRFToken(nonce, sessionID, secret)
	return subtle.ConstantTimeCompare([]byte(submitted), []byte(expected)) == 1
}

// CSRF returns a middleware implementing Double-Submit Cookie (and optional session-HMAC-bound) CSRF protection.
func CSRF(options ...CSRFOptions) CoreMiddleware {
	opts := DefaultCSRFOptions()
	if len(options) > 0 {
		opts = options[0]
	}

	return func(next core.HandlerFunc) core.HandlerFunc {
		return func(c *core.Context) error {
			var sessID string
			if sess := session.FromContext(c.Context()); sess != nil {
				sessID = sess.ID()
			}

			cookieToken := c.Cookie(opts.CookieName)
			if cookieToken == "" {
				cookieToken = signCSRFToken(generateCSRFToken(), sessID, opts.HMACSecret)
				c.SetCookie(core.Cookie{
					Name:     opts.CookieName,
					Value:    cookieToken,
					Path:     opts.CookiePath,
					Domain:   opts.CookieDomain,
					MaxAge:   int(opts.MaxAge.Seconds()),
					Secure:   opts.Secure,
					HttpOnly: opts.HttpOnly,
					SameSite: opts.SameSite,
				})
			}

			method := c.Method()
			if method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions || method == http.MethodTrace {
				return next(c)
			}

			submittedToken := c.Header(opts.HeaderName)
			if submittedToken == "" {
				submittedToken = c.FormValue(opts.FormField)
			}

			if !verifyCSRFToken(submittedToken, cookieToken, sessID, opts.HMACSecret) {
				p := &core.ProblemDetail{
					Type:     "https://bourbon.dev/errors/csrf-token-mismatch",
					Title:    "CSRF Token Mismatch",
					Status:   http.StatusForbidden,
					Detail:   "The request failed CSRF protection check.",
					Instance: c.Path(),
				}
				return &core.Error{Status: http.StatusForbidden, Message: "CSRF Token Mismatch", Problem: p}
			}

			return next(c)
		}
	}
}

// SecurityHeadersOptions configures HTTP security response headers.
type SecurityHeadersOptions struct {
	ContentTypeNosniff bool
	FrameOptions       string
	ReferrerPolicy     string
	HSTSMaxAge         time.Duration
}

// DefaultSecurityHeadersOptions returns recommended baseline HTTP security headers.
func DefaultSecurityHeadersOptions() SecurityHeadersOptions {
	return SecurityHeadersOptions{
		ContentTypeNosniff: true,
		FrameOptions:       "DENY",
		ReferrerPolicy:     "strict-origin-when-cross-origin",
	}
}

// SecurityHeaders injects protective HTTP response headers on every response.
func SecurityHeaders(options ...SecurityHeadersOptions) CoreMiddleware {
	opts := DefaultSecurityHeadersOptions()
	if len(options) > 0 {
		opts = options[0]
	}

	return func(next core.HandlerFunc) core.HandlerFunc {
		return func(c *core.Context) error {
			if opts.ContentTypeNosniff {
				c.SetHeader("X-Content-Type-Options", "nosniff")
			}
			if opts.FrameOptions != "" {
				c.SetHeader("X-Frame-Options", opts.FrameOptions)
			}
			if opts.ReferrerPolicy != "" {
				c.SetHeader("Referrer-Policy", opts.ReferrerPolicy)
			}
			if opts.HSTSMaxAge > 0 {
				c.SetHeader("Strict-Transport-Security", "max-age="+strconv.FormatInt(int64(opts.HSTSMaxAge.Seconds()), 10)+"; includeSubDomains")
			}
			return next(c)
		}
	}
}

// RateLimitOptions configures bounded in-memory fixed-window per-key rate limiting.
type RateLimitOptions struct {
	Limit   int
	Window  time.Duration
	MaxKeys int
	KeyFunc func(c *core.Context) string
}

type rateBucket struct {
	count   int
	resetAt time.Time
}

// RateLimit enforces a per-client request rate limit over a fixed window with bounded key eviction.
func RateLimit(opts RateLimitOptions) CoreMiddleware {
	if opts.Limit <= 0 {
		opts.Limit = 60
	}
	if opts.Window <= 0 {
		opts.Window = time.Minute
	}
	if opts.MaxKeys <= 0 {
		opts.MaxKeys = 10_000
	}
	if opts.KeyFunc == nil {
		opts.KeyFunc = func(c *core.Context) string {
			return c.PeerIP()
		}
	}

	var mu sync.Mutex
	buckets := make(map[string]*rateBucket)

	return func(next core.HandlerFunc) core.HandlerFunc {
		return func(c *core.Context) error {
			key := opts.KeyFunc(c)
			now := time.Now()

			mu.Lock()
			b, ok := buckets[key]
			if !ok && len(buckets) >= opts.MaxKeys {
				for k, v := range buckets {
					if now.After(v.resetAt) {
						delete(buckets, k)
					}
				}
				if len(buckets) >= opts.MaxKeys {
					for k := range buckets {
						delete(buckets, k)
						break
					}
				}
			}
			if !ok || now.After(b.resetAt) {
				b = &rateBucket{count: 0, resetAt: now.Add(opts.Window)}
				buckets[key] = b
			}
			b.count++
			remaining := opts.Limit - b.count
			exceeded := b.count > opts.Limit
			resetUnix := b.resetAt.Unix()
			mu.Unlock()

			c.SetHeader("X-RateLimit-Limit", strconv.Itoa(opts.Limit))
			if remaining < 0 {
				remaining = 0
			}
			c.SetHeader("X-RateLimit-Remaining", strconv.Itoa(remaining))
			c.SetHeader("X-RateLimit-Reset", strconv.FormatInt(resetUnix, 10))

			if exceeded {
				return core.NewError(http.StatusTooManyRequests, "rate limit exceeded")
			}

			return next(c)
		}
	}
}
