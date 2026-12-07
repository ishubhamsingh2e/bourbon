// Package fasthttp provides a high-throughput valyala/fasthttp adapter for Bourbon's core.HTTPDriver, core.Server, and core.Transport.
package fasthttp

import (
	"context"
	"mime/multipart"
	"net"
	"net/http"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/valyala/fasthttp"
	"github.com/valyala/fasthttp/fasthttpadaptor"
)

func init() {
	core.RegisterHTTPDriver("fasthttp", func(cfg core.ServerConfig) (core.HTTPDriver, error) {
		return Config{
			ReadTimeout:        cfg.ReadTimeout,
			WriteTimeout:       cfg.WriteTimeout,
			IdleTimeout:        cfg.IdleTimeout,
			MaxRequestBodySize: int(cfg.MaxBodyBytes),
		}, nil
	})
}

// Config configures the fasthttp HTTPDriver and Server.
type Config struct {
	ReadTimeout        time.Duration
	WriteTimeout       time.Duration
	IdleTimeout        time.Duration
	MaxRequestBodySize int
	Concurrency        int
}

// Open satisfies core.HTTPDriver, returning a configured fasthttp Server.
func (cfg Config) Open(handler core.TransportHandler, srvCfg core.ServerConfig) (core.Server, error) {
	readTimeout := cfg.ReadTimeout
	if readTimeout == 0 {
		readTimeout = srvCfg.ReadTimeout
	}
	if readTimeout == 0 {
		readTimeout = 10 * time.Second
	}

	writeTimeout := cfg.WriteTimeout
	if writeTimeout == 0 {
		writeTimeout = srvCfg.WriteTimeout
	}
	if writeTimeout == 0 {
		writeTimeout = 30 * time.Second
	}

	idleTimeout := cfg.IdleTimeout
	if idleTimeout == 0 {
		idleTimeout = srvCfg.IdleTimeout
	}
	if idleTimeout == 0 {
		idleTimeout = 120 * time.Second
	}

	maxBody := cfg.MaxRequestBodySize
	if maxBody == 0 && srvCfg.MaxBodyBytes > 0 {
		maxBody = int(srvCfg.MaxBodyBytes)
	}

	srv := &fasthttp.Server{
		ReadTimeout:        readTimeout,
		WriteTimeout:       writeTimeout,
		IdleTimeout:        idleTimeout,
		MaxRequestBodySize: maxBody,
		Concurrency:        cfg.Concurrency,
		Handler: func(ctx *fasthttp.RequestCtx) {
			handler(NewTransport(ctx))
		},
	}
	return &Server{srv: srv}, nil
}

// Server wraps *fasthttp.Server to satisfy core.Server.
type Server struct {
	srv *fasthttp.Server
}

// ListenAndServe starts the fasthttp server on addr.
func (s *Server) ListenAndServe(addr string) error {
	return s.srv.ListenAndServe(addr)
}

// Serve accepts connections from ln.
func (s *Server) Serve(ln net.Listener) error {
	return s.srv.Serve(ln)
}

// Shutdown gracefully stops the fasthttp server.
func (s *Server) Shutdown(ctx context.Context) error {
	return s.srv.ShutdownWithContext(ctx)
}

// Transport adapts *fasthttp.RequestCtx to core.Transport.
type Transport struct {
	ctx *fasthttp.RequestCtx
}

// NewTransport wraps ctx in a core.Transport.
func NewTransport(ctx *fasthttp.RequestCtx) *Transport {
	return &Transport{ctx: ctx}
}

// FastCtx returns the underlying *fasthttp.RequestCtx.
func (t *Transport) FastCtx() *fasthttp.RequestCtx {
	return t.ctx
}

// FastCtxFromContext extracts *fasthttp.RequestCtx from c if backed by the fasthttp adapter.
func FastCtxFromContext(c *core.Context) (*fasthttp.RequestCtx, bool) {
	if c == nil {
		return nil, false
	}
	if ft, ok := c.Transport().(*Transport); ok && ft.ctx != nil {
		return ft.ctx, true
	}
	return nil, false
}

// AppHandler returns a fasthttp.RequestHandler dispatching into app.
func AppHandler(app *core.App) fasthttp.RequestHandler {
	return func(ctx *fasthttp.RequestCtx) {
		app.ServeTransport(NewTransport(ctx))
	}
}

func (t *Transport) Method() string     { return string(t.ctx.Method()) }
func (t *Transport) Path() string       { return string(t.ctx.Path()) }
func (t *Transport) RequestURI() string { return string(t.ctx.RequestURI()) }
func (t *Transport) Header(key string) string {
	return string(t.ctx.Request.Header.Peek(key))
}
func (t *Transport) SetHeader(key, value string) {
	t.ctx.Response.Header.Set(key, value)
}
func (t *Transport) ResponseHeader(key string) string {
	return string(t.ctx.Response.Header.Peek(key))
}
func (t *Transport) Query(key string) string {
	return string(t.ctx.QueryArgs().Peek(key))
}
func (t *Transport) QueryMulti(key string) []string {
	raw := t.ctx.QueryArgs().PeekMulti(key)
	if len(raw) == 0 {
		return nil
	}
	out := make([]string, len(raw))
	for i, b := range raw {
		out[i] = string(b)
	}
	return out
}
func (t *Transport) VisitQuery(fn func(key, value string)) {
	for k, v := range t.ctx.QueryArgs().All() {
		fn(string(k), string(v))
	}
}
func (t *Transport) FormValue(key string) string {
	return string(t.ctx.FormValue(key))
}
func (t *Transport) FormFile(key string) (*multipart.FileHeader, error) {
	return t.ctx.FormFile(key)
}
func (t *Transport) MultipartForm() (*multipart.Form, error) {
	return t.ctx.MultipartForm()
}
func (t *Transport) VisitPostArgs(fn func(key, value string)) {
	for k, v := range t.ctx.PostArgs().All() {
		fn(string(k), string(v))
	}
}
func (t *Transport) PostBody() []byte {
	return t.ctx.PostBody()
}
func (t *Transport) Cookie(name string) string {
	return string(t.ctx.Request.Header.Cookie(name))
}
func (t *Transport) SetCookie(ck core.Cookie) {
	fc := fasthttp.AcquireCookie()
	fc.SetKey(ck.Name)
	fc.SetValue(ck.Value)
	if ck.Path != "" {
		fc.SetPath(ck.Path)
	}
	if ck.Domain != "" {
		fc.SetDomain(ck.Domain)
	}
	fc.SetMaxAge(ck.MaxAge)
	fc.SetSecure(ck.Secure)
	fc.SetHTTPOnly(ck.HttpOnly)
	switch ck.SameSite {
	case http.SameSiteStrictMode:
		fc.SetSameSite(fasthttp.CookieSameSiteStrictMode)
	case http.SameSiteNoneMode:
		fc.SetSameSite(fasthttp.CookieSameSiteNoneMode)
	case http.SameSiteLaxMode:
		fc.SetSameSite(fasthttp.CookieSameSiteLaxMode)
	}
	t.ctx.Response.Header.SetCookie(fc)
	fasthttp.ReleaseCookie(fc)
}
func (t *Transport) RemoteAddr() string                { return t.ctx.RemoteAddr().String() }
func (t *Transport) RemoteIP() net.IP                  { return t.ctx.RemoteIP() }
func (t *Transport) SetStatusCode(code int)            { t.ctx.SetStatusCode(code) }
func (t *Transport) StatusCode() int                   { return t.ctx.Response.StatusCode() }
func (t *Transport) Write(p []byte) (int, error)       { return t.ctx.Write(p) }
func (t *Transport) WriteString(s string) (int, error) { return t.ctx.WriteString(s) }
func (t *Transport) ResponseBodyLen() int              { return len(t.ctx.Response.Body()) }
func (t *Transport) Redirect(target string, code int)  { t.ctx.Redirect(target, code) }
func (t *Transport) ServeFile(filePath string) error   { fasthttp.ServeFile(t.ctx, filePath); return nil }
func (t *Transport) UserValue(key any) any             { return t.ctx.UserValue(key) }
func (t *Transport) SetUserValue(key, val any)         { t.ctx.SetUserValue(key, val) }
func (t *Transport) ServeHTTPHandler(h http.Handler)   { fasthttpadaptor.NewFastHTTPHandler(h)(t.ctx) }

var (
	_ core.HTTPDriver        = Config{}
	_ core.Server            = (*Server)(nil)
	_ core.Transport         = (*Transport)(nil)
	_ core.HTTPHandlerBridge = (*Transport)(nil)
)
