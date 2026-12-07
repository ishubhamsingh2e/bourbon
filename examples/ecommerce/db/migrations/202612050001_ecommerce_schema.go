package migrations

import (
	"context"

	"github.com/ishubhamsingh2e/bourbon/framework/database/migrator"
	"github.com/ishubhamsingh2e/bourbon/framework/database/schema"
)

func init() {
	migrator.RegisterGo(migrator.GoMigration{
		Version: 202612050001,
		Name:    "ecommerce_schema",
		Up: func(ctx context.Context) error {
			if err := schema.Create(ctx, "users", func(tbl *schema.Blueprint) {
				tbl.ID()
				tbl.String("name", 120).NotNull()
				tbl.String("email", 255).NotNull().Unique()
				tbl.String("password_hash", 255).NotNull()
				tbl.String("role", 30).NotNull().Default("customer")
				tbl.Timestamps()
			}); err != nil {
				return err
			}

			if err := schema.Create(ctx, "products", func(tbl *schema.Blueprint) {
				tbl.ID()
				tbl.String("name", 160).NotNull()
				tbl.Text("description").NotNull()
				tbl.String("category", 80).NotNull().Default("general")
				tbl.Int("price_cents").NotNull()
				tbl.Int("stock").NotNull().Default(0)
				tbl.String("image_url", 500).NotNull().Default("")
				tbl.Timestamps()
			}); err != nil {
				return err
			}

			if err := schema.Create(ctx, "orders", func(tbl *schema.Blueprint) {
				tbl.ID()
				tbl.ForeignID("user_id").References("users", "id").OnDelete("CASCADE").NotNull()
				tbl.Int("total_cents").NotNull()
				tbl.String("status", 40).NotNull().Default("confirmed")
				tbl.Timestamps()
			}); err != nil {
				return err
			}

			return schema.Create(ctx, "order_items", func(tbl *schema.Blueprint) {
				tbl.ID()
				tbl.ForeignID("order_id").References("orders", "id").OnDelete("CASCADE").NotNull()
				tbl.ForeignID("product_id").References("products", "id").OnDelete("RESTRICT").NotNull()
				tbl.String("product_name", 160).NotNull()
				tbl.Int("quantity").NotNull()
				tbl.Int("unit_price_cents").NotNull()
			})
		},
		Down: func(ctx context.Context) error {
			for _, table := range []string{"order_items", "orders", "products", "users"} {
				if err := schema.DropIfExists(ctx, table); err != nil {
					return err
				}
			}
			return nil
		},
	})
}

// All returns compiled Go migrations in version order.
func All() []migrator.GoMigration {
	return migrator.DefaultGoRegistry.All()
}
