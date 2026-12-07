package core

import (
	stdctx "context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/view"
)

const defaultMaxBodyBytes int64 = 1 << 20 // 1 MiB

// HandlerFunc defines a Bourbon HTTP handler receiving *Context and returning an error.
type HandlerFunc func(c *Context) error

// Lifecycle defines start and graceful shutdown hooks for optional subsystems.
type Lifecycle interface {
	Start(ctx stdctx.Context) error
	Shutdown(ctx stdctx.Context) error
}

// HTTPHandlerBridge is optionally implemented by external Transports
// to execute standard net/http http.Handler instances.
type HTTPHandlerBridge interface {
	ServeHTTPHandler(h http.Handler)
}

// WrapHTTP adapts a standard net/http http.Handler into a Bourbon HandlerFunc.
func WrapHTTP(h http.Handler) HandlerFunc {
	return func(c *Context) error {
		if c.transport == nil {
			return nil
		}
		if st, ok := c.transport.(*StdTransport); ok {
			req := st.r
			if c.Ctx != nil && req != nil {
				req = req.WithContext(c.Ctx)
			}
			h.ServeHTTP(st.w, req)
			st.wroteHeader = true
			return nil
		}
		if bridge, ok := c.transport.(HTTPHandlerBridge); ok {
			bridge.ServeHTTPHandler(h)
			return nil
		}
		return InternalError("transport does not support http.Handler wrapping")
	}
}

// Typed wraps a strongly typed endpoint function into a Bourbon HandlerFunc.
// GET, HEAD, and DELETE requests bind query parameters; other methods bind the request body.
func Typed[Req any, Res any](fn func(ctx stdctx.Context, req Req) (Res, error)) HandlerFunc {
	var zeroReq Req
	reqType := reflect.TypeOf(zeroReq)
	hasReqFields := reqType != nil && reqType.Kind() == reflect.Struct && reqType.NumField() > 0

	var zeroRes Res
	resType := reflect.TypeOf(zeroRes)
	isEmptyRes := resType != nil && resType.Kind() == reflect.Struct && resType.NumField() == 0

	return func(c *Context) error {
		var req Req
		if hasReqFields {
			switch c.Method() {
			case http.MethodGet, http.MethodHead, http.MethodDelete:
				if err := c.BindQuery(&req); err != nil {
					return err
				}
			default:
				if err := c.Bind(&req); err != nil {
					return err
				}
			}
		}

		res, err := fn(c.Context(), req)
		if err != nil {
			return err
		}

		if isEmptyRes {
			return c.NoContent(http.StatusNoContent)
		}
		return c.JSON(http.StatusOK, res)
	}
}

// Option configures a core.App instance.
type Option func(*App)

// App is the minimal Bourbon HTTP application shell.
type App struct {
	router          Router[HandlerFunc]
	ctxPool         sync.Pool
	addr            string
	driver          HTTPDriver
	server          Server
	errorHandler    ErrorHandler
	maxBodyBytes    int64
	shutdownTimeout time.Duration
	lifecycles      []Lifecycle
	renderer        view.Renderer
	trustedProxies  []netip.Prefix
}

// New constructs a Bourbon App defaulting to Go's inbuilt net/http driver (or a single registered HTTP adapter)
// and fallback router. Pass WithRouter(router.NewCore()) or use router.NewApp(...) for Radix Trie routing,
// and WithHTTPDriver(...) to select an HTTP engine explicitly.
func New(opts ...Option) *App {
	a := &App{
		addr:            ":8080",
		errorHandler:    DefaultErrorHandler,
		maxBodyBytes:    defaultMaxBodyBytes,
		shutdownTimeout: 10 * time.Second,
		lifecycles:      make([]Lifecycle, 0),
	}

	for _, opt := range opts {
		if opt != nil {
			opt(a)
		}
	}

	a.ctxPool = sync.Pool{
		New: func() any {
			return &Context{}
		},
	}

	if a.router == nil {
		a.router = newFallbackRouter(a.DispatchHandler)
	}

	return a
}

// DispatchHandler executes a matched HandlerFunc on t using App's pooled Context and ErrorHandler.
func (a *App) DispatchHandler(h HandlerFunc, t Transport) {
	c := a.ctxPool.Get().(*Context)
	c.reset(t, a.maxBodyBytes)
	c.app = a
	defer func() {
		c.reset(nil, 0)
		a.ctxPool.Put(c)
	}()
	if err := h(c); err != nil {
		a.errorHandler(c, err)
	}
}

// WithAddr sets the TCP listen address (default ":8080").
func WithAddr(addr string) Option {
	return func(a *App) {
		if addr != "" {
			a.addr = addr
		}
	}
}

// WithHTTPDriver sets the HTTPDriver used to construct the Server (default StdHTTPDriver).
func WithHTTPDriver(driver HTTPDriver) Option {
	return func(a *App) {
		if driver != nil {
			a.driver = driver
		}
	}
}

// WithServer provides a custom Server implementation directly.
func WithServer(srv Server) Option {
	return func(a *App) {
		if srv != nil {
			a.server = srv
		}
	}
}

// WithRouter injects a custom Router[HandlerFunc] implementation (e.g., router.NewCore()).
func WithRouter(r Router[HandlerFunc]) Option {
	return func(a *App) {
		if r != nil {
			a.router = r
		}
	}
}

// WithErrorHandler overrides the centralized HTTP error handler.
func WithErrorHandler(fn ErrorHandler) Option {
	return func(a *App) {
		if fn != nil {
			a.errorHandler = fn
		}
	}
}

// WithMaxBodyBytes sets the maximum request body size enforced by Context.BindJSON (default 1 MiB; <= 0 disables).
func WithMaxBodyBytes(n int64) Option {
	return func(a *App) {
		a.maxBodyBytes = n
	}
}

// WithShutdownTimeout sets the graceful shutdown timeout (default 10s).
func WithShutdownTimeout(d time.Duration) Option {
	return func(a *App) {
		if d > 0 {
			a.shutdownTimeout = d
		}
	}
}

// WithLifecycle attaches one or more Lifecycle hooks started before HTTP serve and shut down in reverse order.
func WithLifecycle(hooks ...Lifecycle) Option {
	return func(a *App) {
		for _, h := range hooks {
			if h != nil {
				a.lifecycles = append(a.lifecycles, h)
			}
		}
	}
}

// WithRenderer attaches a default template/view renderer for Context.View and Context.Respond.
func WithRenderer(r view.Renderer) Option {
	return func(a *App) {
		if r != nil {
			a.renderer = r
		}
	}
}

// WithTrustedProxies configures CIDR ranges whose X-Forwarded-For / X-Real-IP headers
// are honored by Context.ClientIP(). Without this, ClientIP() uses RemoteAddr only.
func WithTrustedProxies(cidrs ...string) Option {
	return func(a *App) {
		for _, raw := range cidrs {
			if p, err := netip.ParsePrefix(strings.TrimSpace(raw)); err == nil {
				a.trustedProxies = append(a.trustedProxies, p)
			}
		}
	}
}

// Router returns the application's Router[HandlerFunc].
func (a *App) Router() Router[HandlerFunc] {
	return a.router
}

// Use appends global middlewares executed on every matched route.
func (a *App) Use(mw ...MiddlewareFunc[HandlerFunc]) {
	a.router.Use(mw...)
}

// ServeHTTP implements http.Handler, dispatching requests through the configured Router.
func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.ServeTransport(NewStdTransport(w, r, a.maxBodyBytes))
}

// ServeTransport dispatches an incoming Transport request through the configured Router.
func (a *App) ServeTransport(t Transport) {
	if td, ok := a.router.(TransportDispatcher); ok {
		td.ServeTransport(t)
		return
	}
	if st, ok := t.(*StdTransport); ok {
		a.router.ServeHTTP(st.w, st.r)
		return
	}
	t.SetStatusCode(http.StatusInternalServerError)
	_, _ = t.WriteString("router does not implement TransportDispatcher")
}

// Server ensures and returns the active Server instance.
func (a *App) Server() (Server, error) {
	if err := a.ensureServer(); err != nil {
		return nil, err
	}
	return a.server, nil
}

func (a *App) ensureServer() error {
	if a.server != nil {
		return nil
	}
	cfg := ServerConfig{
		Addr:         a.addr,
		MaxBodyBytes: a.maxBodyBytes,
	}
	if a.driver == nil {
		drv, err := defaultHTTPDriver(cfg)
		if err != nil {
			return err
		}
		a.driver = drv
	}
	srv, err := a.driver.Open(a.ServeTransport, cfg)
	if err != nil {
		return err
	}
	a.server = srv
	return nil
}

// Run starts lifecycle hooks, listens for HTTP traffic, and handles graceful shutdown.
func (a *App) Run(ctx stdctx.Context) error {
	for _, lc := range a.lifecycles {
		if err := lc.Start(ctx); err != nil {
			return fmt.Errorf("core: lifecycle start failed: %w", err)
		}
	}

	if td, ok := a.router.(TransportDispatcher); ok {
		td.Compile()
	}
	if err := a.ensureServer(); err != nil {
		_ = a.shutdownLifecycles(stdctx.Background())
		return err
	}

	ln, err := net.Listen("tcp", a.addr)
	if err != nil {
		_ = a.shutdownLifecycles(stdctx.Background())
		return fmt.Errorf("core: listen failed: %w", err)
	}

	serverErr := make(chan error, 1)
	go func() {
		if err := a.server.Serve(ln); err != nil {
			serverErr <- err
		}
	}()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigChan)

	select {
	case <-ctx.Done():
	case <-sigChan:
	case err := <-serverErr:
		_ = a.shutdownLifecycles(stdctx.Background())
		return fmt.Errorf("core: http server failed: %w", err)
	}

	shutdownCtx, cancel := stdctx.WithTimeout(stdctx.Background(), a.shutdownTimeout)
	defer cancel()
	return a.Shutdown(shutdownCtx)
}

// Shutdown drains the HTTP server first and then shuts down lifecycle hooks in reverse order.
func (a *App) Shutdown(ctx stdctx.Context) error {
	var errs []error
	if a.server != nil {
		if err := a.server.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("core: http server shutdown failed: %w", err))
		}
	}
	if err := a.shutdownLifecycles(ctx); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (a *App) shutdownLifecycles(ctx stdctx.Context) error {
	var errs []error
	for i := len(a.lifecycles) - 1; i >= 0; i-- {
		if err := a.lifecycles[i].Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("core: lifecycle shutdown failed: %w", err))
		}
	}
	return errors.Join(errs...)
}
