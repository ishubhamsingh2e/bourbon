package main

import (
	"context"
	"log"
	"os"

	"ecommerce/config"
	_ "ecommerce/db/migrations"

	"github.com/ishubhamsingh2e/bourbon/adapters/sqlite"
	"github.com/ishubhamsingh2e/bourbon/framework/database/migrator"
)

func main() {
	cfg := config.Load()
	db, err := sqlite.Open(sqlite.Config{DSN: cfg.DBDSN})
	if err != nil {
		log.Fatalf("migrate: open sqlite failed: %v", err)
	}
	defer func() { _ = db.Close() }()

	if err := migrator.RunGoCLI(context.Background(), db, nil, os.Stdout, os.Args[1:]...); err != nil {
		log.Fatalf("migrate: %v", err)
	}
}
