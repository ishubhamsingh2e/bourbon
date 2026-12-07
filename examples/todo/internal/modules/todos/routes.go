package todos

import (
	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
)

// RegisterRoutes mounts SSR todo pages and form endpoints onto r.
func RegisterRoutes(r router.Router[core.HandlerFunc], h *Handler) {
	r.Get("/", h.Home)
	r.Get("/todos", h.Index)
	r.Get("/todos/new", h.NewPage)
	r.Post("/todos", h.Create)
	r.Post("/todos/seed", h.Seed)
	r.Get("/todos/{id}", h.Show)
	r.Get("/todos/{id}/edit", h.EditPage)
	r.Post("/todos/{id}/update", h.Update)
	r.Post("/todos/{id}/toggle", h.Toggle)
	r.Post("/todos/{id}/delete", h.Delete)
}
