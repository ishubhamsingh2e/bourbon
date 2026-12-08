package router

import (
	"net/http"
	"strings"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
)

// MethodHandlers maps HTTP methods to Bourbon handlers for a single route.
type MethodHandlers struct {
	Get     core.HandlerFunc
	Post    core.HandlerFunc
	Put     core.HandlerFunc
	Patch   core.HandlerFunc
	Delete  core.HandlerFunc
	Head    core.HandlerFunc
	Options core.HandlerFunc
	Any     core.HandlerFunc
}

// Methods returns a core.HandlerFunc that dispatches incoming requests by HTTP method,
// handles OPTIONS automatically, and returns 405 Method Not Allowed with an Allow header
// when the method is not supported.
func Methods(h MethodHandlers) core.HandlerFunc {
	var allowed []string
	if h.Get != nil {
		allowed = append(allowed, http.MethodGet)
		if h.Head == nil {
			allowed = append(allowed, http.MethodHead)
		}
	}
	if h.Head != nil && h.Get == nil {
		allowed = append(allowed, http.MethodHead)
	}
	if h.Post != nil {
		allowed = append(allowed, http.MethodPost)
	}
	if h.Put != nil {
		allowed = append(allowed, http.MethodPut)
	}
	if h.Patch != nil {
		allowed = append(allowed, http.MethodPatch)
	}
	if h.Delete != nil {
		allowed = append(allowed, http.MethodDelete)
	}
	if h.Options != nil {
		allowed = append(allowed, http.MethodOptions)
	} else if len(allowed) > 0 {
		allowed = append(allowed, http.MethodOptions)
	}
	allowHeader := strings.Join(allowed, ", ")

	return func(c *core.Context) error {
		switch c.Method() {
		case http.MethodGet:
			if h.Get != nil {
				return h.Get(c)
			}
		case http.MethodHead:
			if h.Head != nil {
				return h.Head(c)
			}
			if h.Get != nil {
				return h.Get(c)
			}
		case http.MethodPost:
			if h.Post != nil {
				return h.Post(c)
			}
		case http.MethodPut:
			if h.Put != nil {
				return h.Put(c)
			}
		case http.MethodPatch:
			if h.Patch != nil {
				return h.Patch(c)
			}
		case http.MethodDelete:
			if h.Delete != nil {
				return h.Delete(c)
			}
		case http.MethodOptions:
			if h.Options != nil {
				return h.Options(c)
			}
			if allowHeader != "" {
				c.SetHeader("Allow", allowHeader)
				return c.NoContent(http.StatusNoContent)
			}
		}
		if h.Any != nil {
			return h.Any(c)
		}
		if allowHeader != "" {
			c.SetHeader("Allow", allowHeader)
		}
		return core.NewError(http.StatusMethodNotAllowed, http.StatusText(http.StatusMethodNotAllowed))
	}
}
