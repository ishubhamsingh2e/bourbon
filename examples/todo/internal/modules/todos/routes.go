package todos

import (
	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
)

// RegisterRoutes mounts SSR todo pages and form endpoints onto r.
func RegisterRoutes(r router.Router[core.HandlerFunc], h *Handler) {
	r.Handle("/", router.Methods(router.MethodHandlers{Get: h.Home}))
	r.Handle("/todos", router.Methods(router.MethodHandlers{Get: h.Index, Post: h.Create}))
	r.Handle("/todos/new", router.Methods(router.MethodHandlers{Get: h.NewPage}))
	r.Handle("/todos/seed", router.Methods(router.MethodHandlers{Post: h.Seed}))
	r.Handle("/todos/{id}", router.Methods(router.MethodHandlers{Get: h.Show}))
	r.Handle("/todos/{id}/edit", router.Methods(router.MethodHandlers{Get: h.EditPage}))
	r.Handle("/todos/{id}/update", router.Methods(router.MethodHandlers{Post: h.Update}))
	r.Handle("/todos/{id}/toggle", router.Methods(router.MethodHandlers{Post: h.Toggle}))
	r.Handle("/todos/{id}/delete", router.Methods(router.MethodHandlers{Post: h.Delete}))
}
