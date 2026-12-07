package router

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"mime/multipart"
	"net"
	"net/http"
	"runtime/debug"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/database"
)

// CoreMiddleware is a middleware wrapping a Bourbon core.HandlerFunc.
type CoreMiddleware = core.MiddlewareFunc[core.HandlerFunc]

// DefaultsOptions configures or overrides individual middlewares in Defaults.
type DefaultsOptions struct {
	Logger          *slog.Logger
	SkipRecovery    bool
	SkipLogger      bool
	SkipRequestID   bool
	SkipSecurity    bool
	SkipCORS        bool
	Recovery        CoreMiddleware
	RequestLogger   CoreMiddleware
	RequestID       CoreMiddleware
	SecurityHeaders CoreMiddleware
	CORS            CoreMiddleware
}

// Defaults returns the baseline Bourbon HTTP middleware stack (Recovery, Logger, RequestID, SecurityHeaders, CORS).
// Any slot can be skipped or overridden via DefaultsOptions.
func Defaults(logger *slog.Logger, opts ...DefaultsOptions) []CoreMiddleware {
	var cfg DefaultsOptions
	if len(opts) > 0 {
		cfg = opts[0]
	}
	if cfg.Logger == nil {
		cfg.Logger = logger
	}

	var stack []CoreMiddleware
	if !cfg.SkipRecovery {
		if cfg.Recovery != nil {
			stack = append(stack, cfg.Recovery)
		} else {
			stack = append(stack, Recovery(cfg.Logger))
		}
	}
	if !cfg.SkipLogger {
		if cfg.RequestLogger != nil {
			stack = append(stack, cfg.RequestLogger)
		} else {
			stack = append(stack, Logger(cfg.Logger))
		}
	}
	if !cfg.SkipRequestID {
		if cfg.RequestID != nil {
			stack = append(stack, cfg.RequestID)
		} else {
			stack = append(stack, RequestID())
		}
	}
	if !cfg.SkipSecurity {
		if cfg.SecurityHeaders != nil {
			stack = append(stack, cfg.SecurityHeaders)
		} else {
			stack = append(stack, SecurityHeaders())
		}
	}
	if !cfg.SkipCORS {
		if cfg.CORS != nil {
			stack = append(stack, cfg.CORS)
		} else {
			stack = append(stack, CORS())
		}
	}
	return stack
}

// AdaptHTTP wraps a standard net/http middleware into a Bourbon CoreMiddleware.
func AdaptHTTP(mw func(http.Handler) http.Handler) CoreMiddleware {
	return func(next core.HandlerFunc) core.HandlerFunc {
		return func(c *core.Context) error {
			var handlerErr error
			h := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				c.WithContext(r.Context())
				handlerErr = next(c)
			}))
			if err := core.WrapHTTP(h)(c); err != nil {
				return err
			}
			return handlerErr
		}
	}
}

// WithDB attaches a database.DB handle to each request context for database.From(ctx) / repository lookups.
func WithDB(db database.DB) CoreMiddleware {
	return func(next core.HandlerFunc) core.HandlerFunc {
		return func(c *core.Context) error {
			if db != nil {
				c.WithContext(database.WithDB(c.Context(), db))
			}
			return next(c)
		}
	}
}

// Timeout returns a middleware that cancels the request context if execution exceeds duration,
// guarding against concurrent writes after timeout.
func Timeout(duration time.Duration) CoreMiddleware {
	return func(next core.HandlerFunc) core.HandlerFunc {
		return func(c *core.Context) error {
			ctx, cancel := context.WithTimeout(c.Context(), duration)
			defer cancel()

			tt := &timeoutTransport{inner: c.Transport()}
			child := core.NewTransportContext(tt)
			child.WithContext(ctx)

			errCh := make(chan error, 1)
			go func() {
				errCh <- next(child)
			}()

			select {
			case err := <-errCh:
				return err
			case <-ctx.Done():
				tt.markTimedOut()
				return core.NewError(http.StatusGatewayTimeout, "request timeout", ctx.Err())
			}
		}
	}
}

type timeoutTransport struct {
	mu       sync.Mutex
	timedOut bool
	inner    core.Transport
}

func (t *timeoutTransport) markTimedOut() {
	t.mu.Lock()
	t.timedOut = true
	t.mu.Unlock()
}

func (t *timeoutTransport) Method() string { return t.inner.Method() }
func (t *timeoutTransport) Path() string   { return t.inner.Path() }
func (t *timeoutTransport) RequestURI() string {
	return t.inner.RequestURI()
}
func (t *timeoutTransport) Header(key string) string { return t.inner.Header(key) }
func (t *timeoutTransport) SetHeader(key, value string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.timedOut {
		t.inner.SetHeader(key, value)
	}
}
func (t *timeoutTransport) ResponseHeader(key string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.timedOut {
		return ""
	}
	return t.inner.ResponseHeader(key)
}
func (t *timeoutTransport) Query(key string) string           { return t.inner.Query(key) }
func (t *timeoutTransport) QueryMulti(key string) []string    { return t.inner.QueryMulti(key) }
func (t *timeoutTransport) VisitQuery(fn func(string, string)) { t.inner.VisitQuery(fn) }
func (t *timeoutTransport) FormValue(key string) string       { return t.inner.FormValue(key) }
func (t *timeoutTransport) FormFile(key string) (*multipart.FileHeader, error) {
	return t.inner.FormFile(key)
}
func (t *timeoutTransport) MultipartForm() (*multipart.Form, error) {
	return t.inner.MultipartForm()
}
func (t *timeoutTransport) VisitPostArgs(fn func(string, string)) { t.inner.VisitPostArgs(fn) }
func (t *timeoutTransport) PostBody() []byte                      { return t.inner.PostBody() }
func (t *timeoutTransport) Cookie(name string) string             { return t.inner.Cookie(name) }
func (t *timeoutTransport) SetCookie(ck core.Cookie) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.timedOut {
		t.inner.SetCookie(ck)
	}
}
func (t *timeoutTransport) RemoteAddr() string { return t.inner.RemoteAddr() }
func (t *timeoutTransport) RemoteIP() net.IP   { return t.inner.RemoteIP() }
func (t *timeoutTransport) SetStatusCode(code int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.timedOut {
		t.inner.SetStatusCode(code)
	}
}
func (t *timeoutTransport) StatusCode() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.timedOut {
		return http.StatusGatewayTimeout
	}
	return t.inner.StatusCode()
}
func (t *timeoutTransport) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.timedOut {
		return len(p), nil
	}
	return t.inner.Write(p)
}
func (t *timeoutTransport) WriteString(s string) (int, error) {
	return t.Write([]byte(s))
}
func (t *timeoutTransport) ResponseBodyLen() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.timedOut {
		return 0
	}
	return t.inner.ResponseBodyLen()
}
func (t *timeoutTransport) Redirect(target string, code int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.timedOut {
		t.inner.Redirect(target, code)
	}
}
func (t *timeoutTransport) ServeFile(filePath string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.timedOut {
		return nil
	}
	return t.inner.ServeFile(filePath)
}
func (t *timeoutTransport) UserValue(key any) any { return t.inner.UserValue(key) }
func (t *timeoutTransport) SetUserValue(key, val any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.inner.SetUserValue(key, val)
}

// Recovery returns a middleware that recovers from panics, logs stack traces, and returns a 500 error.
func Recovery(logger ...*slog.Logger) CoreMiddleware {
	var l *slog.Logger
	if len(logger) > 0 && logger[0] != nil {
		l = logger[0]
	} else {
		l = slog.Default()
	}

	return func(next core.HandlerFunc) core.HandlerFunc {
		return func(c *core.Context) (err error) {
			defer func() {
				if rec := recover(); rec != nil {
					stack := string(debug.Stack())
					l.Error("panic recovered in HTTP handler",
						slog.Any("error", rec),
						slog.String("path", c.Path()),
						slog.String("method", c.Method()),
						slog.String("stack", stack),
					)
					p := core.NewProblemDetail(http.StatusInternalServerError, "Internal Server Error", "An unexpected server error occurred.")
					err = &core.Error{
						Status:  http.StatusInternalServerError,
						Message: "Internal Server Error",
						Err:     fmt.Errorf("panic: %v", rec),
						Problem: p,
					}
				}
			}()

			return next(c)
		}
	}
}

// Logger emits structured log events for incoming HTTP requests.
func Logger(logger ...*slog.Logger) CoreMiddleware {
	var l *slog.Logger
	if len(logger) > 0 && logger[0] != nil {
		l = logger[0]
	} else {
		l = slog.Default()
	}

	return func(next core.HandlerFunc) core.HandlerFunc {
		return func(c *core.Context) error {
			start := time.Now()
			err := next(c)
			latency := time.Since(start)

			attrs := []any{
				slog.String("method", c.Method()),
				slog.String("path", c.Path()),
				slog.String("remote_addr", c.ClientIP()),
				slog.Int("status", c.StatusCode()),
				slog.Duration("latency", latency),
				slog.Int("bytes", c.ResponseBodyLen()),
			}
			if err != nil {
				attrs = append(attrs, slog.Any("error", err))
			}

			l.Info("http request", attrs...)
			return err
		}
	}
}

// HeaderXRequestID is the HTTP header key used for request correlation.
const HeaderXRequestID = "X-Request-ID"

type reqIDContextKey struct{}

var (
	requestIDKey = reqIDContextKey{}
	reqIDPrefix  = initRequestIDPrefix()
	reqIDCounter atomic.Uint64
)

func initRequestIDPrefix() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "0000000000000000-"
	}
	return hex.EncodeToString(b[:]) + "-"
}

// GetReqID returns a request ID from the given context if one exists.
func GetReqID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if reqID, ok := ctx.Value(requestIDKey).(string); ok {
		return reqID
	}
	return ""
}

func generateRequestID() string {
	n := reqIDCounter.Add(1)
	var buf [40]byte
	out := append(buf[:0], reqIDPrefix...)
	out = strconv.AppendUint(out, n, 16)
	return string(out)
}

// RequestID extracts or generates an X-Request-ID header and injects it into context.
func RequestID() CoreMiddleware {
	return func(next core.HandlerFunc) core.HandlerFunc {
		return func(c *core.Context) error {
			reqID := c.Header(HeaderXRequestID)
			if reqID == "" {
				reqID = generateRequestID()
			}

			c.SetHeader(HeaderXRequestID, reqID)
			c.WithContext(context.WithValue(c.Context(), requestIDKey, reqID))
			return next(c)
		}
	}
}
