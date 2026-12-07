package migrations

import (
	"context"

	"github.com/ishubhamsingh2e/bourbon/framework/database/migrator"
	"github.com/ishubhamsingh2e/bourbon/framework/database/schema"
)

func init() {
	migrator.RegisterGo(migrator.GoMigration{
		Version: 202612050001,
		Name:    "create_todos_table",
		Up: func(ctx context.Context) error {
			return schema.Create(ctx, "todos", func(tbl *schema.Blueprint) {
				tbl.ID()
				tbl.String("title", 200).NotNull()
				tbl.Text("description").NotNull()
				tbl.String("priority", 20).NotNull().Default("medium")
				tbl.Bool("completed").NotNull().Default(false)
				tbl.Timestamps()
			})
		},
		Down: func(ctx context.Context) error {
			return schema.DropIfExists(ctx, "todos")
		},
	})
}

// All returns every compiled Go migration in execution order.
func All() []migrator.GoMigration {
	return migrator.DefaultGoRegistry.All()
}
