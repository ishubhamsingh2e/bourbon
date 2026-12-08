package router

import (
	"fmt"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/session"
)

// SessionOptions configures stateful session cookie behavior.
type SessionOptions struct {
	CookieName string
	CookiePath string
	Domain     string
	MaxAge     time.Duration
	Secure     bool
	HttpOnly   bool
	SameSite   http.SameSite
}

// DefaultSessionOptions returns secure defaults for session cookies.
func DefaultSessionOptions() SessionOptions {
	return SessionOptions{
		CookieName: "bourbon_session",
		CookiePath: "/",
		MaxAge:     24 * time.Hour,
		HttpOnly:   true,
		SameSite:   http.SameSiteLaxMode,
	}
}

// Session returns a middleware that manages stateful session cookies and persistence.
func Session(store session.Store, options ...SessionOptions) CoreMiddleware {
	opts := DefaultSessionOptions()
	if len(options) > 0 {
		opts = options[0]
	}

	return func(next core.HandlerFunc) core.HandlerFunc {
		return func(c *core.Context) error {
			sessionID := c.Cookie(opts.CookieName)

			sess, err := store.Load(c.Context(), sessionID)
			if err != nil || sess == nil {
				sess = session.New("")
			}

			c.WithContext(session.WithSession(c.Context(), sess))

			var committed bool
			commit := func() {
				if committed {
					return
				}
				committed = true
				if sess.IsDestroyed() {
					if sessionID != "" {
						_ = store.Destroy(c.Context(), sessionID)
					}
					c.SetCookie(core.Cookie{
						Name:   opts.CookieName,
						Value:  "",
						Path:   opts.CookiePath,
						Domain: opts.Domain,
						MaxAge: -1,
					})
				} else if sess.IsModified() || sess.ID() != sessionID {
					_ = store.Save(c.Context(), sess, opts.MaxAge)
					c.SetCookie(core.Cookie{
						Name:     opts.CookieName,
						Value:    sess.ID(),
						Path:     opts.CookiePath,
						Domain:   opts.Domain,
						MaxAge:   int(opts.MaxAge.Seconds()),
						Secure:   opts.Secure,
						HttpOnly: opts.HttpOnly,
						SameSite: opts.SameSite,
					})
				}
			}

			if hook, ok := c.Transport().(interface{ RegisterBeforeCommit(func()) }); ok {
				hook.RegisterBeforeCommit(commit)
			}

			handlerErr := next(c)
			commit()
			return handlerErr
		}
	}
}

// StaticOptions configures static file delivery and cache policies.
type StaticOptions struct {
	Prefix       string
	IndexFile    string
	CacheControl string
	EnableETag   bool
}

// DefaultStaticOptions provides production-ready caching defaults.
func DefaultStaticOptions() StaticOptions {
	return StaticOptions{
		Prefix:       "/static",
		IndexFile:    "index.html",
		CacheControl: "public, max-age=3600",
		EnableETag:   true,
	}
}

// Static returns a middleware that serves static assets from an fs.FS (disk or embed.FS).
func Static(fsys fs.FS, options ...StaticOptions) CoreMiddleware {
	opts := DefaultStaticOptions()
	if len(options) > 0 {
		opts = options[0]
	}

	prefix := "/" + strings.Trim(opts.Prefix, "/")
	httpFS := http.FS(fsys)
	fileHandler := core.WrapHTTP(http.StripPrefix(prefix, http.FileServer(httpFS)))

	return func(next core.HandlerFunc) core.HandlerFunc {
		return func(c *core.Context) error {
			path := c.Path()
			if !strings.HasPrefix(path, prefix) {
				return next(c)
			}

			relPath := strings.TrimPrefix(path, prefix)
			relPath = strings.TrimPrefix(relPath, "/")
			if relPath == "" {
				relPath = opts.IndexFile
			}

			file, err := fsys.Open(relPath)
			if err != nil {
				return next(c)
			}
			defer func() { _ = file.Close() }()

			stat, err := file.Stat()
			if err != nil || stat.IsDir() {
				return next(c)
			}

			if opts.EnableETag {
				etag := fmt.Sprintf(`"%x-%x"`, stat.ModTime().Unix(), stat.Size())
				c.SetHeader("ETag", etag)

				if match := c.Header("If-None-Match"); match == etag {
					return c.NoContent(http.StatusNotModified)
				}
			}

			if opts.CacheControl != "" {
				c.SetHeader("Cache-Control", opts.CacheControl)
			}

			return fileHandler(c)
		}
	}
}
