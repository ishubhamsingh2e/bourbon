package main

import (
	"context"
	"log"
	"os"

	"todo/config"
	"todo/db/migrations"

	"github.com/ishubhamsingh2e/bourbon/framework/database/migrator"
)

func main() {
	cfg := config.Load()
	db, err := cfg.DBDriver().Open()
	if err != nil {
		log.Fatalf("migrate: open database failed: %v", err)
	}
	defer func() { _ = db.Close() }()

	if err := migrator.RunGoCLI(context.Background(), db, nil, os.Stdout, os.Args[1:]...); err != nil {
		log.Fatalf("migrate: %v", err)
	}
	_ = migrations.All
}
