package main

import (
	"context"
	"fmt"
	"log"

	"todo/config"
	"todo/db/migrations"
	"todo/db/seeds"

	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/database/migrator"
)

func main() {
	cfg := config.Load()
	db, err := cfg.DBDriver().Open()
	if err != nil {
		log.Fatalf("seed: open database failed: %v", err)
	}
	defer func() { _ = db.Close() }()

	ctx := database.WithDB(context.Background(), db)
	runner := migrator.NewGoRunner(db, nil, migrations.All()...)
	if err := runner.Migrate(ctx); err != nil {
		log.Fatalf("seed: migration failed: %v", err)
	}

	inserted, err := seeds.SeedTodos(ctx, true)
	if err != nil {
		log.Fatalf("seed: failed inserting seed data: %v", err)
	}
	fmt.Printf("Seeded %d todo item(s)\n", inserted)
}
