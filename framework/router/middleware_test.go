package router_test

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
	"github.com/ishubhamsingh2e/bourbon/framework/session"
	"github.com/ishubhamsingh2e/bourbon/framework/session/memstore"
)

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

	app.Router().Get("/ok", func(c *core.Context) error {
		return c.Text(http.StatusOK, "ok")
	})
	app.Router().Get("/panic", func(c *core.Context) error {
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
	app.Router().Get("/form", func(c *core.Context) error {
		return c.Text(http.StatusOK, "form")
	})
	app.Router().Post("/submit", func(c *core.Context) error {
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
	store := memstore.New(0)
	defer store.Close()

	fsys := fstest.MapFS{
		"app.js": &fstest.MapFile{Data: []byte("console.log('hi');")},
	}

	app := router.NewApp()
	app.Use(
		router.Session(store),
		router.Static(fsys, router.StaticOptions{Prefix: "/static"}),
		router.RateLimit(router.RateLimitOptions{Limit: 2, Window: time.Minute}),
	)

	app.Router().Get("/set", func(c *core.Context) error {
		session.FromContext(c.Context()).Set("user", "alice")
		return c.Text(http.StatusOK, "set")
	})
	app.Router().Get("/get", func(c *core.Context) error {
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
	staticApp.Router().Get("/static/*", func(c *core.Context) error {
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
	corsApp.Router().Get("/data", func(c *core.Context) error { return c.Text(http.StatusOK, "ok") })
	corsRec := execApp(corsApp, http.MethodGet, "/data", nil, map[string]string{"Origin": "https://evil.example"})
	if corsRec.Header().Get("Access-Control-Allow-Origin") != "*" || corsRec.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Fatalf("unexpected CORS wildcard+credentials headers: %v", corsRec.Header())
	}

	// 2. RateLimit ignores spoofed XFF and caps MaxKeys
	rlApp := router.NewApp()
	rlApp.Use(router.RateLimit(router.RateLimitOptions{Limit: 1, Window: time.Minute, MaxKeys: 2}))
	rlApp.Router().Get("/rl", func(c *core.Context) error { return c.Text(http.StatusOK, "ok") })
	r1 := execApp(rlApp, http.MethodGet, "/rl", nil, map[string]string{"X-Forwarded-For": "1.1.1.1"})
	r2 := execApp(rlApp, http.MethodGet, "/rl", nil, map[string]string{"X-Forwarded-For": "2.2.2.2"})
	if r1.Code != http.StatusOK || r2.Code != http.StatusTooManyRequests {
		t.Fatalf("expected peer IP rate limit to block spoofed XFF: r1=%d r2=%d", r1.Code, r2.Code)
	}

	// 3. Timeout drops late writes safely under -race
	toApp := router.NewApp()
	toApp.Use(router.Timeout(10 * time.Millisecond))
	toApp.Router().Get("/slow", func(c *core.Context) error {
		time.Sleep(40 * time.Millisecond)
		return c.Text(http.StatusOK, "too-late")
	})
	toRec := execApp(toApp, http.MethodGet, "/slow", nil, nil)
	if toRec.Code != http.StatusGatewayTimeout {
		t.Fatalf("expected 504 Gateway Timeout, got %d", toRec.Code)
	}
	time.Sleep(50 * time.Millisecond)
}
