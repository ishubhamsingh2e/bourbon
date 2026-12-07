package database_test

import (
	"testing"

	"github.com/ishubhamsingh2e/bourbon/framework/database"
)

func TestInAndAllowIdentifier(t *testing.T) {
	q, args, err := database.In("SELECT id, name FROM users WHERE id IN (?) AND active = ?", []int{10, 20, 30}, true)
	if err != nil {
		t.Fatalf("In failed: %v", err)
	}
	if q != "SELECT id, name FROM users WHERE id IN (?, ?, ?) AND active = ?" {
		t.Fatalf("unexpected query: %s", q)
	}
	if len(args) != 4 || args[0] != 10 || args[2] != 30 || args[3] != true {
		t.Fatalf("unexpected args: %+v", args)
	}

	if _, _, err := database.In("SELECT * FROM users WHERE id IN (?)", []int{}); err == nil {
		t.Fatalf("expected error on empty slice")
	}

	col, err := database.AllowIdentifier("created_at", "created_at", "name")
	if err != nil || col != "created_at" {
		t.Fatalf("AllowIdentifier failed: col=%s err=%v", col, err)
	}
	if _, err := database.AllowIdentifier("id; DROP TABLE users", "created_at", "name"); err == nil {
		t.Fatalf("expected rejection for non-allowlisted identifier")
	}
}
