package todos

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/repository"
)

// Store encapsulates todo persistence operations built on Bourbon's generic repository API.
type Store struct{}

// List returns todos ordered newest first, optionally filtered by status ("pending", "done", or "all").
func (s Store) List(ctx context.Context, status string) ([]Todo, error) {
	q := repository.Query[Todo]().OrderBy("created_at", "DESC")
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "pending":
		q = q.WhereEq("completed", false)
	case "done", "completed":
		q = q.WhereEq("completed", true)
	}
	return q.Get(ctx)
}

// Find fetches a single todo by ID.
func (s Store) Find(ctx context.Context, id string) (*Todo, error) {
	return repository.Find[Todo](ctx, id)
}

// Create validates input values and persists a new todo.
func (s Store) Create(ctx context.Context, title, description, priority string) (*Todo, error) {
	now := time.Now().UTC()
	todo := &Todo{
		ID:          newID(),
		Title:       strings.TrimSpace(title),
		Description: strings.TrimSpace(description),
		Priority:    normalizePriority(priority),
		Completed:   false,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := repository.Create(ctx, todo); err != nil {
		return nil, err
	}
	return todo, nil
}

// Update modifies editable fields on an existing todo via partial Patch.
func (s Store) Update(ctx context.Context, id, title, description, priority string, completed bool) error {
	return repository.Patch[Todo](ctx, id, map[string]any{
		"title":       strings.TrimSpace(title),
		"description": strings.TrimSpace(description),
		"priority":    normalizePriority(priority),
		"completed":   completed,
		"updated_at":  time.Now().UTC(),
	})
}

// Toggle flips completion status on a todo.
func (s Store) Toggle(ctx context.Context, id string) error {
	item, err := repository.Find[Todo](ctx, id)
	if err != nil {
		return err
	}
	return repository.Patch[Todo](ctx, id, map[string]any{
		"completed":  !item.Completed,
		"updated_at": time.Now().UTC(),
	})
}

// Delete removes a todo record permanently.
func (s Store) Delete(ctx context.Context, id string) error {
	return repository.Delete[Todo](ctx, id)
}

func normalizePriority(p string) string {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "high", "low":
		return strings.ToLower(strings.TrimSpace(p))
	default:
		return "medium"
	}
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
