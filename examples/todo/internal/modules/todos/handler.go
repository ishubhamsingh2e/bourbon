package todos

import (
	"net/http"
	"strings"

	"todo/db/seeds"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/validation"
)

// Handler serves SSR HTML pages and form actions for Todo CRUD.
type Handler struct {
	store Store
}

// NewHandler constructs a Todo SSR handler.
func NewHandler() *Handler {
	return &Handler{store: Store{}}
}

var todoSchema = validation.New().
	Field("title", validation.Required(), validation.MinLength(2), validation.MaxLength(200))

// Home redirects root requests to the SSR todo index.
func (h *Handler) Home(c *core.Context) error {
	return c.Redirect(http.StatusSeeOther, "/todos")
}

// Index renders the todo list with status filters and quick-create controls.
func (h *Handler) Index(c *core.Context) error {
	status := c.QueryDefault("status", "all")
	items, err := h.store.List(c.Context(), status)
	if err != nil {
		return err
	}

	return c.View(http.StatusOK, "todos/index.html", map[string]any{
		"PageTitle": "Todos - Bourbon SSR",
		"Status":    status,
		"Todos":     items,
		"Count":     len(items),
	})
}

// NewPage renders the dedicated create-todo form.
func (h *Handler) NewPage(c *core.Context) error {
	return c.View(http.StatusOK, "todos/new.html", map[string]any{
		"PageTitle":   "New Todo - Bourbon SSR",
		"Priority":    "medium",
		"TitleValue":  "",
		"Description": "",
	})
}

// Create validates the submitted HTML form and persists a new todo.
func (h *Handler) Create(c *core.Context) error {
	title := strings.TrimSpace(c.FormValue("title"))
	description := strings.TrimSpace(c.FormValue("description"))
	priority := c.FormDefault("priority", "medium")

	if err := todoSchema.Validate(map[string]any{"title": title}); err != nil {
		return c.View(http.StatusUnprocessableEntity, "todos/new.html", map[string]any{
			"PageTitle":   "New Todo - Bourbon SSR",
			"Error":       "Title must be between 2 and 200 characters.",
			"TitleValue":  title,
			"Description": description,
			"Priority":    priority,
		})
	}

	if _, err := h.store.Create(c.Context(), title, description, priority); err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, "/todos")
}

// Show renders the detail view for a single todo.
func (h *Handler) Show(c *core.Context) error {
	item, err := h.store.Find(c.Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return c.View(http.StatusOK, "todos/show.html", map[string]any{
		"PageTitle": item.Title + " - Bourbon SSR",
		"Todo":      item,
	})
}

// EditPage renders the edit form for an existing todo.
func (h *Handler) EditPage(c *core.Context) error {
	item, err := h.store.Find(c.Context(), c.Param("id"))
	if err != nil {
		return err
	}
	return c.View(http.StatusOK, "todos/edit.html", map[string]any{
		"PageTitle": "Edit: " + item.Title,
		"Todo":      item,
	})
}

// Update validates and applies changes to an existing todo.
func (h *Handler) Update(c *core.Context) error {
	id := c.Param("id")
	title := strings.TrimSpace(c.FormValue("title"))
	description := strings.TrimSpace(c.FormValue("description"))
	priority := c.FormDefault("priority", "medium")
	completed := c.FormBool("completed", false)

	if err := todoSchema.Validate(map[string]any{"title": title}); err != nil {
		existing, err := h.store.Find(c.Context(), id)
		if err != nil {
			return err
		}
		existing.Title = title
		existing.Description = description
		existing.Priority = priority
		existing.Completed = completed
		return c.View(http.StatusUnprocessableEntity, "todos/edit.html", map[string]any{
			"PageTitle": "Edit Todo",
			"Error":     "Title must be between 2 and 200 characters.",
			"Todo":      existing,
		})
	}

	if err := h.store.Update(c.Context(), id, title, description, priority, completed); err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, "/todos/"+id)
}

// Toggle flips completion state and redirects back to the list or referer.
func (h *Handler) Toggle(c *core.Context) error {
	if err := h.store.Toggle(c.Context(), c.Param("id")); err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, "/todos")
}

// Delete removes a todo and redirects back to the list.
func (h *Handler) Delete(c *core.Context) error {
	if err := h.store.Delete(c.Context(), c.Param("id")); err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, "/todos")
}

// Seed runs the idempotent database seed script and redirects back to the list.
func (h *Handler) Seed(c *core.Context) error {
	if _, err := seeds.SeedTodos(c.Context(), true); err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, "/todos")
}
