package router_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
	"github.com/ishubhamsingh2e/bourbon/framework/session"
)

type stubSessionStore struct {
	mu   sync.RWMutex
	data map[string]*session.Session
}

func newStubSessionStore() *stubSessionStore {
	return &stubSessionStore{data: make(map[string]*session.Session)}
}
func (s *stubSessionStore) Load(_ context.Context, id string) (*session.Session, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sess, ok := s.data[id]
	if !ok {
		return nil, errors.New("session not found")
	}
	return sess, nil
}
func (s *stubSessionStore) Save(_ context.Context, sess *session.Session, _ time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[sess.ID()] = sess
	return nil
}
func (s *stubSessionStore) Destroy(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data, id)
	return nil
}

func execApp(app *core.App, method, target string, body []byte, headers map[string]string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, bytes.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, ck := range cookies {
		req.AddCookie(ck)
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}

func TestUnifiedRouterMiddlewaresAndDefaultsOverride(t *testing.T) {
	discardLog := slog.New(slog.NewTextHandler(io.Discard, nil))
	app := router.NewApp()

	app.Use(router.Defaults(discardLog, router.DefaultsOptions{
		SkipCORS: true,
		RequestID: func(next core.HandlerFunc) core.HandlerFunc {
			return func(c *core.Context) error {
				c.SetHeader("X-Custom-Req-ID", "override-1")
				return next(c)
			}
		},
	})...)

	app.Router().Handle("/ok", func(c *core.Context) error {
		return c.Text(http.StatusOK, "ok")
	})
	app.Router().Handle("/panic", func(c *core.Context) error {
		panic("boom")
	})

	rec := execApp(app, http.MethodGet, "/ok", nil, nil)
	if rec.Code != http.StatusOK || rec.Header().Get("X-Custom-Req-ID") != "override-1" {
		t.Fatalf("unexpected ok response: code=%d hdr=%v", rec.Code, rec.Header())
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("expected SecurityHeaders X-Frame-Options=DENY, got %q", rec.Header().Get("X-Frame-Options"))
	}

	recPanic := execApp(app, http.MethodGet, "/panic", nil, nil)
	if recPanic.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on recovered panic, got %d", recPanic.Code)
	}
}

func TestCSRFMiddleware(t *testing.T) {
	app := router.NewApp()
	app.Use(router.CSRF())
	app.Router().Handle("/form", func(c *core.Context) error {
		return c.Text(http.StatusOK, "form")
	})
	app.Router().Handle("/submit", func(c *core.Context) error {
		return c.Text(http.StatusOK, "submitted")
	})

	getRec := execApp(app, http.MethodGet, "/form", nil, nil)
	var csrfCookie *http.Cookie
	for _, ck := range getRec.Result().Cookies() {
		if ck.Name == "bourbon_csrf" {
			csrfCookie = ck
			break
		}
	}
	if csrfCookie == nil || csrfCookie.Value == "" {
		t.Fatalf("expected bourbon_csrf cookie to be set")
	}

	badRec := execApp(app, http.MethodPost, "/submit", nil, nil, csrfCookie)
	if badRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on missing CSRF header, got %d", badRec.Code)
	}

	okRec := execApp(app, http.MethodPost, "/submit", nil, map[string]string{"X-CSRF-Token": csrfCookie.Value}, csrfCookie)
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid CSRF token, got %d", okRec.Code)
	}
}

func TestSessionAndStaticAndRateLimit(t *testing.T) {
	store := newStubSessionStore()

	fsys := fstest.MapFS{
		"app.js": &fstest.MapFile{Data: []byte("console.log('hi');")},
	}

	app := router.NewApp()
	app.Use(
		router.Session(store),
		router.Static(fsys, router.StaticOptions{Prefix: "/static"}),
		router.RateLimit(router.RateLimitOptions{Limit: 2, Window: time.Minute}),
	)

	app.Router().Handle("/set", func(c *core.Context) error {
		session.FromContext(c.Context()).Set("user", "alice")
		return c.Text(http.StatusOK, "set")
	})
	app.Router().Handle("/get", func(c *core.Context) error {
		return c.Text(http.StatusOK, session.FromContext(c.Context()).GetString("user"))
	})

	setRec := execApp(app, http.MethodGet, "/set", nil, nil)
	var sessCookie *http.Cookie
	for _, ck := range setRec.Result().Cookies() {
		if ck.Name == "bourbon_session" {
			sessCookie = ck
			break
		}
	}
	if sessCookie == nil {
		t.Fatal("expected bourbon_session cookie")
	}

	getRec := execApp(app, http.MethodGet, "/get", nil, nil, sessCookie)
	if getRec.Body.String() != "alice" {
		t.Fatalf("expected session user alice, got %q", getRec.Body.String())
	}

	// 3rd request hits RateLimit (limit=2)
	limitRec := execApp(app, http.MethodGet, "/get", nil, nil, sessCookie)
	if limitRec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 Too Many Requests, got %d", limitRec.Code)
	}

	// Static check on fresh app
	staticApp := router.NewApp()
	staticApp.Use(router.Static(fsys, router.StaticOptions{Prefix: "/static"}))
	staticApp.Router().Handle("/static/*", func(c *core.Context) error {
		return c.Text(http.StatusNotFound, "Not Found")
	})
	staticRec := execApp(staticApp, http.MethodGet, "/static/app.js", nil, nil)
	if staticRec.Code != http.StatusOK || staticRec.Body.String() != "console.log('hi');" {
		t.Fatalf("static failed: code=%d body=%q", staticRec.Code, staticRec.Body.String())
	}
}

func TestSecurityHardeningCORS_RateLimit_Timeout(t *testing.T) {
	// 1. CORS wildcard must not reflect arbitrary origin with credentials
	corsApp := router.NewApp()
	corsApp.Use(router.CORS(router.CORSOptions{
		AllowOrigins:     []string{"*"},
		AllowCredentials: true,
	}))
	corsApp.Router().Handle("/data", func(c *core.Context) error { return c.Text(http.StatusOK, "ok") })
	corsRec := execApp(corsApp, http.MethodGet, "/data", nil, map[string]string{"Origin": "https://evil.example"})
	if corsRec.Header().Get("Access-Control-Allow-Origin") != "*" || corsRec.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Fatalf("unexpected CORS wildcard+credentials headers: %v", corsRec.Header())
	}

	// 2. RateLimit ignores spoofed XFF and caps MaxKeys
	rlApp := router.NewApp()
	rlApp.Use(router.RateLimit(router.RateLimitOptions{Limit: 1, Window: time.Minute, MaxKeys: 2}))
	rlApp.Router().Handle("/rl", func(c *core.Context) error { return c.Text(http.StatusOK, "ok") })
	r1 := execApp(rlApp, http.MethodGet, "/rl", nil, map[string]string{"X-Forwarded-For": "1.1.1.1"})
	r2 := execApp(rlApp, http.MethodGet, "/rl", nil, map[string]string{"X-Forwarded-For": "2.2.2.2"})
	if r1.Code != http.StatusOK || r2.Code != http.StatusTooManyRequests {
		t.Fatalf("expected peer IP rate limit to block spoofed XFF: r1=%d r2=%d", r1.Code, r2.Code)
	}

	// 3. Timeout drops late writes safely under -race
	toApp := router.NewApp()
	toApp.Use(router.Timeout(10 * time.Millisecond))
	toApp.Router().Handle("/slow", func(c *core.Context) error {
		time.Sleep(40 * time.Millisecond)
		return c.Text(http.StatusOK, "too-late")
	})
	toRec := execApp(toApp, http.MethodGet, "/slow", nil, nil)
	if toRec.Code != http.StatusGatewayTimeout {
		t.Fatalf("expected 504 Gateway Timeout, got %d", toRec.Code)
	}
	time.Sleep(50 * time.Millisecond)

	// 4. Timeout preserves app, params, store, and ClientIP on fast path
	fastApp := router.NewApp()
	fastApp.Use(func(next core.HandlerFunc) core.HandlerFunc {
		return func(c *core.Context) error {
			c.Set("user_id", "u-1")
			return next(c)
		}
	})
	fastApp.Use(router.Timeout(200 * time.Millisecond))
	fastApp.Router().Get("/users/{id}", func(c *core.Context) error {
		uid, _ := c.Get("user_id")
		return c.Text(http.StatusOK, c.Param("id")+":"+uid.(string)+":"+c.ClientIP())
	})
	reqFast := httptest.NewRequest(http.MethodGet, "/users/42", nil)
	reqFast.RemoteAddr = "10.0.0.5:1234"
	recFast := httptest.NewRecorder()
	fastApp.ServeHTTP(recFast, reqFast)
	if recFast.Code != http.StatusOK || recFast.Body.String() != "42:u-1:10.0.0.5" {
		t.Fatalf("Timeout fast path mismatch: %d %q", recFast.Code, recFast.Body.String())
	}
}

type stubRateLimitStore struct {
	mu     sync.Mutex
	counts map[string]int64
}

func (s *stubRateLimitStore) Increment(_ context.Context, key string, _ time.Duration) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.counts == nil {
		s.counts = make(map[string]int64)
	}
	s.counts[key]++
	return s.counts[key], nil
}

func TestSecurityMiddlewareEnhancements(t *testing.T) {
	// 1. CORS AllowOriginFunc + Vary: Origin
	corsApp := router.NewApp()
	corsApp.Use(router.CORS(router.CORSOptions{
		AllowOriginFunc:  func(origin string) bool { return strings.HasSuffix(origin, ".bourbon.dev") },
		AllowMethods:     []string{http.MethodGet, http.MethodPost},
		AllowCredentials: true,
	}))
	corsApp.Router().Get("/ping", func(c *core.Context) error { return c.Text(http.StatusOK, "pong") })
	recCORS := execApp(corsApp, http.MethodGet, "/ping", nil, map[string]string{"Origin": "https://app.bourbon.dev"})
	if recCORS.Header().Get("Access-Control-Allow-Origin") != "https://app.bourbon.dev" ||
		recCORS.Header().Get("Vary") != "Origin" ||
		recCORS.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatalf("unexpected CORS headers: %v", recCORS.Header())
	}

	// 2. CSRF Fetch Metadata (blocks cross-site, permits same-origin)
	csrfApp := router.NewApp()
	csrfApp.Use(router.CSRF())
	csrfApp.Router().Post("/save", func(c *core.Context) error { return c.Text(http.StatusOK, "saved") })
	crossRec := execApp(csrfApp, http.MethodPost, "/save", nil, map[string]string{"Sec-Fetch-Site": "cross-site"})
	if crossRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-site Fetch Metadata, got %d", crossRec.Code)
	}
	sameRec := execApp(csrfApp, http.MethodPost, "/save", nil, map[string]string{"Sec-Fetch-Site": "same-origin"})
	if sameRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for same-origin Fetch Metadata, got %d", sameRec.Code)
	}

	// 3. SecurityHeaders CSPNonce + PermissionsPolicy
	secApp := router.NewApp()
	secApp.Use(router.SecurityHeaders(router.SecurityHeadersOptions{
		ContentTypeNosniff:    true,
		ContentSecurityPolicy: "default-src 'self'; script-src 'nonce-{nonce}'",
		CSPNonce:              true,
		PermissionsPolicy:     "geolocation=()",
	}))
	secApp.Router().Get("/sec", func(c *core.Context) error {
		return c.Text(http.StatusOK, router.CSPNonce(c))
	})
	secRec := execApp(secApp, http.MethodGet, "/sec", nil, nil)
	nonce := secRec.Body.String()
	if nonce == "" || !strings.Contains(secRec.Header().Get("Content-Security-Policy"), "'nonce-"+nonce+"'") {
		t.Fatalf("CSP nonce mismatch: body=%q csp=%q", nonce, secRec.Header().Get("Content-Security-Policy"))
	}
	if secRec.Header().Get("Permissions-Policy") != "geolocation=()" {
		t.Fatalf("missing Permissions-Policy: %q", secRec.Header().Get("Permissions-Policy"))
	}

	// 4. RateLimit with custom RateLimitStore
	rlStoreApp := router.NewApp()
	rlStoreApp.Use(router.RateLimit(router.RateLimitOptions{
		Limit:  1,
		Window: time.Minute,
		Store:  &stubRateLimitStore{},
	}))
	rlStoreApp.Router().Get("/limited", func(c *core.Context) error { return c.Text(http.StatusOK, "ok") })
	if r1 := execApp(rlStoreApp, http.MethodGet, "/limited", nil, nil); r1.Code != http.StatusOK {
		t.Fatalf("expected 200 on first request, got %d", r1.Code)
	}
	if r2 := execApp(rlStoreApp, http.MethodGet, "/limited", nil, nil); r2.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on second request, got %d", r2.Code)
	}
}
