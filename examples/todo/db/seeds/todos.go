package seeds

import (
	"context"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/repository"
)

type seedTodo struct {
	ID          string    `db:"id,primary"`
	Title       string    `db:"title"`
	Description string    `db:"description"`
	Priority    string    `db:"priority"`
	Completed   bool      `db:"completed"`
	CreatedAt   time.Time `db:"created_at"`
	UpdatedAt   time.Time `db:"updated_at"`
}

func (seedTodo) TableName() string { return "todos" }

// SeedTodos inserts sample todo items if the todos table is empty.
// When force is true, missing seed records are inserted by ID without duplicating existing rows.
func SeedTodos(ctx context.Context, force bool) (int, error) {
	if !force {
		count, err := repository.Query[seedTodo]().Count(ctx)
		if err != nil {
			return 0, err
		}
		if count > 0 {
			return 0, nil
		}
	}

	now := time.Now().UTC()
	samples := []seedTodo{
		{
			ID:          "seed-1",
			Title:       "Explore Bourbon project structure",
			Description: "Review config, db/migrations, db/seeds, internal/modules, and SSR templates.",
			Priority:    "high",
			Completed:   true,
			CreatedAt:   now.Add(-2 * time.Hour),
			UpdatedAt:   now.Add(-1 * time.Hour),
		},
		{
			ID:          "seed-2",
			Title:       "Inspect schema.Blueprint Go migrations",
			Description: "Run `go run ./cmd/migrate status` or `dryrun` to preview generated DDL.",
			Priority:    "medium",
			Completed:   false,
			CreatedAt:   now.Add(-1 * time.Hour),
			UpdatedAt:   now.Add(-1 * time.Hour),
		},
		{
			ID:          "seed-3",
			Title:       "Create, edit, filter, and toggle SSR todos",
			Description: "Exercise all CRUD views powered by core.Context and template.Engine.",
			Priority:    "low",
			Completed:   false,
			CreatedAt:   now,
			UpdatedAt:   now,
		},
	}

	inserted := 0
	for _, sample := range samples {
		item := sample
		n, err := repository.Query[seedTodo]().WhereEq("id", item.ID).Count(ctx)
		if err != nil {
			return inserted, err
		}
		if n > 0 {
			continue
		}
		if err := repository.Create(ctx, &item); err != nil {
			return inserted, err
		}
		inserted++
	}
	return inserted, nil
}
