package core

import (
	stdctx "context"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Cookie describes an HTTP cookie written via Transport.SetCookie.
type Cookie struct {
	Name     string
	Value    string
	Path     string
	Domain   string
	MaxAge   int
	Secure   bool
	HttpOnly bool
	SameSite http.SameSite
}

// Transport abstracts an incoming HTTP request and outgoing response across HTTP engines.
type Transport interface {
	Method() string
	Path() string
	RequestURI() string
	Header(key string) string
	SetHeader(key, value string)
	ResponseHeader(key string) string
	Query(key string) string
	QueryMulti(key string) []string
	VisitQuery(fn func(key, value string))
	FormValue(key string) string
	FormFile(key string) (*multipart.FileHeader, error)
	MultipartForm() (*multipart.Form, error)
	VisitPostArgs(fn func(key, value string))
	PostBody() []byte
	Cookie(name string) string
	SetCookie(ck Cookie)
	RemoteAddr() string
	RemoteIP() net.IP
	SetStatusCode(code int)
	StatusCode() int
	Write(p []byte) (int, error)
	WriteString(s string) (int, error)
	ResponseBodyLen() int
	Redirect(target string, code int)
	ServeFile(filePath string) error
	UserValue(key any) any
	SetUserValue(key, val any)
}

// TransportHandler dispatches a single incoming Transport request.
type TransportHandler func(t Transport)

// ServerConfig holds listener and timeout settings passed to an HTTPDriver.
type ServerConfig struct {
	Addr         string
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	IdleTimeout  time.Duration
	MaxBodyBytes int64
}

// Server defines an HTTP server lifecycle compatible with net/http or pluggable HTTP adapters.
type Server interface {
	ListenAndServe(addr string) error
	Serve(ln net.Listener) error
	Shutdown(ctx stdctx.Context) error
}

// HTTPDriver opens a Server backed by a specific HTTP engine for the given handler.
type HTTPDriver interface {
	Open(handler TransportHandler, cfg ServerConfig) (Server, error)
}

// DriverOpener constructs an HTTPDriver from configuration.
type DriverOpener func(cfg ServerConfig) (HTTPDriver, error)

var (
	httpDriversMu    sync.RWMutex
	httpDrivers      = make(map[string]DriverOpener)
	httpAdapterNames []string
)

// RegisterHTTPDriver registers a named HTTP driver.
func RegisterHTTPDriver(name string, opener DriverOpener) {
	if name == "" || opener == nil {
		return
	}
	lower := strings.ToLower(name)
	httpDriversMu.Lock()
	_, existed := httpDrivers[lower]
	httpDrivers[lower] = opener
	if !existed && lower != "http" && lower != "stdlib" {
		httpAdapterNames = append(httpAdapterNames, lower)
	}
	httpDriversMu.Unlock()
}

// OpenHTTPDriver resolves a registered HTTPDriver by name.
func OpenHTTPDriver(name string, cfg ServerConfig) (HTTPDriver, error) {
	httpDriversMu.RLock()
	opener, ok := httpDrivers[strings.ToLower(name)]
	httpDriversMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("core: unknown HTTP driver %q", name)
	}
	return opener(cfg)
}

func defaultHTTPDriver(cfg ServerConfig) (HTTPDriver, error) {
	httpDriversMu.RLock()
	adapters := append([]string(nil), httpAdapterNames...)
	var opener DriverOpener
	if len(adapters) == 1 {
		opener = httpDrivers[adapters[0]]
	}
	httpDriversMu.RUnlock()

	switch len(adapters) {
	case 0:
		return StdHTTPDriver{}, nil
	case 1:
		return opener(cfg)
	default:
		return nil, fmt.Errorf("core: multiple HTTP drivers registered (%s); select one with WithHTTPDriver", strings.Join(adapters, ", "))
	}
}

func init() {
	RegisterHTTPDriver("http", func(cfg ServerConfig) (HTTPDriver, error) {
		return StdHTTPDriver{}, nil
	})
	RegisterHTTPDriver("stdlib", func(cfg ServerConfig) (HTTPDriver, error) {
		return StdHTTPDriver{}, nil
	})
}

// StdHTTPDriver implements HTTPDriver using Go's inbuilt net/http.Server.
type StdHTTPDriver struct{}

// Open constructs a standard net/http Server dispatching into handler.
func (StdHTTPDriver) Open(handler TransportHandler, cfg ServerConfig) (Server, error) {
	readTimeout := cfg.ReadTimeout
	if readTimeout == 0 {
		readTimeout = 10 * time.Second
	}
	writeTimeout := cfg.WriteTimeout
	if writeTimeout == 0 {
		writeTimeout = 30 * time.Second
	}
	idleTimeout := cfg.IdleTimeout
	if idleTimeout == 0 {
		idleTimeout = 120 * time.Second
	}

	srv := &http.Server{
		Addr:         cfg.Addr,
		ReadTimeout:  readTimeout,
		WriteTimeout: writeTimeout,
		IdleTimeout:  idleTimeout,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			handler(NewStdTransport(w, r, cfg.MaxBodyBytes))
		}),
	}
	return &stdHTTPServer{srv: srv}, nil
}

type stdHTTPServer struct {
	srv *http.Server
}

func (s *stdHTTPServer) ListenAndServe(addr string) error {
	if addr != "" {
		s.srv.Addr = addr
	}
	err := s.srv.ListenAndServe()
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}

func (s *stdHTTPServer) Serve(ln net.Listener) error {
	err := s.srv.Serve(ln)
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}

func (s *stdHTTPServer) Shutdown(ctx stdctx.Context) error {
	return s.srv.Shutdown(ctx)
}

// StdTransport implements Transport over Go's standard http.ResponseWriter and *http.Request.
type StdTransport struct {
	w            http.ResponseWriter
	r            *http.Request
	maxBodyBytes int64
	status       int
	wroteHeader  bool
	respLen      int
	bodyOnce     sync.Once
	bodyBytes    []byte
	queryCache   url.Values
	userValues   map[any]any
	beforeCommit []func()
}

// NewStdTransport wraps w and r in a core.Transport.
func NewStdTransport(w http.ResponseWriter, r *http.Request, maxBodyBytes int64) *StdTransport {
	return &StdTransport{
		w:            w,
		r:            r,
		maxBodyBytes: maxBodyBytes,
		status:       http.StatusOK,
	}
}

// Request returns the underlying *http.Request.
func (t *StdTransport) Request() *http.Request { return t.r }

// ResponseWriter returns the underlying http.ResponseWriter.
func (t *StdTransport) ResponseWriter() http.ResponseWriter { return t.w }

func (t *StdTransport) Method() string {
	if t.r == nil {
		return ""
	}
	return t.r.Method
}

func (t *StdTransport) Path() string {
	if t.r == nil || t.r.URL == nil {
		return ""
	}
	return t.r.URL.Path
}

func (t *StdTransport) RequestURI() string {
	if t.r == nil {
		return ""
	}
	if t.r.RequestURI != "" {
		return t.r.RequestURI
	}
	if t.r.URL != nil {
		return t.r.URL.RequestURI()
	}
	return ""
}

func (t *StdTransport) Header(key string) string {
	if t.r == nil {
		return ""
	}
	return t.r.Header.Get(key)
}

func (t *StdTransport) SetHeader(key, value string) {
	if t.w != nil {
		t.w.Header().Set(key, value)
	}
}

func (t *StdTransport) ResponseHeader(key string) string {
	if t.w == nil {
		return ""
	}
	return t.w.Header().Get(key)
}

func (t *StdTransport) ensureQuery() url.Values {
	if t.queryCache == nil && t.r != nil && t.r.URL != nil {
		t.queryCache = t.r.URL.Query()
	}
	return t.queryCache
}

func (t *StdTransport) Query(key string) string {
	return t.ensureQuery().Get(key)
}

func (t *StdTransport) QueryMulti(key string) []string {
	return t.ensureQuery()[key]
}

func (t *StdTransport) VisitQuery(fn func(key, value string)) {
	for k, vals := range t.ensureQuery() {
		for _, v := range vals {
			fn(k, v)
		}
	}
}

func (t *StdTransport) FormValue(key string) string {
	if t.r == nil {
		return ""
	}
	t.limitBodyForForm()
	return t.r.FormValue(key)
}

func (t *StdTransport) FormFile(key string) (*multipart.FileHeader, error) {
	if t.r == nil {
		return nil, BadRequest("request is nil")
	}
	_, fh, err := t.r.FormFile(key)
	return fh, err
}

func (t *StdTransport) MultipartForm() (*multipart.Form, error) {
	if t.r == nil {
		return nil, BadRequest("request is nil")
	}
	limit := t.maxBodyBytes
	if limit <= 0 {
		limit = defaultMaxBodyBytes
	}
	if err := t.r.ParseMultipartForm(limit); err != nil {
		return nil, err
	}
	return t.r.MultipartForm, nil
}

func (t *StdTransport) VisitPostArgs(fn func(key, value string)) {
	if t.r == nil {
		return
	}
	t.limitBodyForForm()
	_ = t.r.ParseForm()
	for k, vals := range t.r.PostForm {
		for _, v := range vals {
			fn(k, v)
		}
	}
}

func (t *StdTransport) limitBodyForForm() {
	if t.maxBodyBytes > 0 && t.r != nil && t.r.Body != nil && t.r.PostForm == nil {
		t.r.Body = http.MaxBytesReader(t.w, t.r.Body, t.maxBodyBytes)
	}
}

func (t *StdTransport) PostBody() []byte {
	t.bodyOnce.Do(func() {
		if t.r == nil || t.r.Body == nil {
			return
		}
		var reader io.Reader = t.r.Body
		if t.maxBodyBytes > 0 {
			reader = io.LimitReader(t.r.Body, t.maxBodyBytes+1)
		}
		b, err := io.ReadAll(reader)
		if err == nil {
			t.bodyBytes = b
		}
	})
	return t.bodyBytes
}

func (t *StdTransport) Cookie(name string) string {
	if t.r == nil {
		return ""
	}
	ck, err := t.r.Cookie(name)
	if err != nil {
		return ""
	}
	return ck.Value
}

func (t *StdTransport) SetCookie(ck Cookie) {
	if t.w == nil {
		return
	}
	http.SetCookie(t.w, &http.Cookie{
		Name:     ck.Name,
		Value:    ck.Value,
		Path:     ck.Path,
		Domain:   ck.Domain,
		MaxAge:   ck.MaxAge,
		Secure:   ck.Secure,
		HttpOnly: ck.HttpOnly,
		SameSite: ck.SameSite,
	})
}

func (t *StdTransport) RemoteAddr() string {
	if t.r == nil {
		return ""
	}
	return t.r.RemoteAddr
}

func (t *StdTransport) RemoteIP() net.IP {
	if t.r == nil || t.r.RemoteAddr == "" {
		return nil
	}
	host, _, err := net.SplitHostPort(t.r.RemoteAddr)
	if err != nil {
		host = t.r.RemoteAddr
	}
	return net.ParseIP(strings.TrimSpace(host))
}

func (t *StdTransport) SetStatusCode(code int) {
	t.status = code
}

// RegisterBeforeCommit schedules fn to run right before HTTP response headers are committed.
func (t *StdTransport) RegisterBeforeCommit(fn func()) {
	if fn != nil {
		t.beforeCommit = append(t.beforeCommit, fn)
	}
}

func (t *StdTransport) runBeforeCommit() {
	for _, fn := range t.beforeCommit {
		fn()
	}
	t.beforeCommit = nil
}

// FlushStatus commits the configured status code when no response body will be written.
func (t *StdTransport) FlushStatus() {
	if t.w != nil && !t.wroteHeader {
		t.runBeforeCommit()
		t.wroteHeader = true
		t.w.WriteHeader(t.status)
	}
}

func (t *StdTransport) StatusCode() int {
	return t.status
}

func (t *StdTransport) Write(p []byte) (int, error) {
	if t.w == nil {
		return len(p), nil
	}
	if !t.wroteHeader {
		t.runBeforeCommit()
		t.wroteHeader = true
		t.w.WriteHeader(t.status)
	}
	n, err := t.w.Write(p)
	t.respLen += n
	return n, err
}

func (t *StdTransport) WriteString(s string) (int, error) {
	return t.Write([]byte(s))
}

func (t *StdTransport) ResponseBodyLen() int {
	return t.respLen
}

func (t *StdTransport) Redirect(target string, code int) {
	if t.w != nil && t.r != nil {
		t.runBeforeCommit()
		t.status = code
		t.wroteHeader = true
		http.Redirect(t.w, t.r, target, code)
	}
}

func (t *StdTransport) ServeFile(filePath string) error {
	if t.w == nil || t.r == nil {
		return nil
	}
	t.runBeforeCommit()
	t.wroteHeader = true
	http.ServeFile(t.w, t.r, filePath)
	return nil
}

func (t *StdTransport) UserValue(key any) any {
	if t.userValues == nil {
		return nil
	}
	return t.userValues[key]
}

func (t *StdTransport) SetUserValue(key, val any) {
	if t.userValues == nil {
		t.userValues = make(map[any]any, 4)
	}
	t.userValues[key] = val
}
