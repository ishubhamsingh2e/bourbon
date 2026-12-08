package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/di"
)

func TestSQLiteAdapterStructure(t *testing.T) {
	fakeDB := &sql.DB{}
	db := New(fakeDB)

	if db.db != fakeDB {
		t.Errorf("db pointer mismatch")
	}

	replica := db.Replica()
	if replica == nil {
		t.Errorf("expected non-nil replica")
	}
}

func TestSQLiteDILifecycle(t *testing.T) {
	c := di.New()
	c.Singleton(func() (database.DB, error) {
		return Open(Config{DSN: "file::memory:?cache=shared"})
	})

	var db database.DB
	if err := c.Resolve(&db); err != nil {
		t.Fatalf("failed resolving database.DB: %v", err)
	}
	defer func() { _ = db.Close() }()

	if err := db.Ping(context.Background()); err != nil {
		t.Fatalf("failed pinging sqlite db: %v", err)
	}
}

func TestSQLiteWALAndPoolConfig(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "wal.db")
	db, err := Open(Config{
		DSN:             dsn,
		EnableWAL:       true,
		MaxOpenConns:    2,
		MaxIdleConns:    1,
		ConnMaxLifetime: time.Minute,
	})
	if err != nil {
		t.Fatalf("Open with WAL failed: %v", err)
	}
	defer func() { _ = db.Close() }()

	var mode string
	if err := db.QueryRow(context.Background(), "PRAGMA journal_mode;").Scan(&mode); err != nil {
		t.Fatalf("failed querying journal_mode: %v", err)
	}
	if mode != "wal" {
		t.Fatalf("expected WAL journal_mode, got %q", mode)
	}
}
