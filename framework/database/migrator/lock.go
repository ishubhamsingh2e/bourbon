package migrator

import (
	"context"
	"database/sql"
	"fmt"
	"hash/fnv"
	"sync"

	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/database/dialect"
)

var localMigrationLocks sync.Map // map[string]*sync.Mutex

type lockExecer interface {
	ExecContextOrExec(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowInt(ctx context.Context, query string, args ...any) (int, error)
}

type dbLockAdapter struct{ db database.DB }

func (a dbLockAdapter) ExecContextOrExec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return a.db.Exec(ctx, query, args...)
}
func (a dbLockAdapter) QueryRowInt(ctx context.Context, query string, args ...any) (int, error) {
	var v int
	return v, a.db.QueryRow(ctx, query, args...).Scan(&v)
}

type sqlDBLockAdapter struct{ db *sql.DB }

func (a sqlDBLockAdapter) ExecContextOrExec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return a.db.ExecContext(ctx, query, args...)
}
func (a sqlDBLockAdapter) QueryRowInt(ctx context.Context, query string, args ...any) (int, error) {
	var v int
	return v, a.db.QueryRowContext(ctx, query, args...).Scan(&v)
}

// AcquireAdvisoryLock acquires a dialect-appropriate migration lock so concurrent instances do not race.
func AcquireAdvisoryLock(ctx context.Context, db database.DB, d dialect.Dialect, lockName string) (func() error, error) {
	if db == nil || d == nil {
		return acquireAdvisoryLockWith(ctx, nil, "", lockName)
	}
	return acquireAdvisoryLockWith(ctx, dbLockAdapter{db: db}, d.Name(), lockName)
}

// AcquireSQLAdvisoryLock acquires a dialect-appropriate migration lock using a raw *sql.DB.
func AcquireSQLAdvisoryLock(ctx context.Context, db *sql.DB, dialectName, lockName string) (func() error, error) {
	if db == nil {
		return acquireAdvisoryLockWith(ctx, nil, "", lockName)
	}
	return acquireAdvisoryLockWith(ctx, sqlDBLockAdapter{db: db}, dialectName, lockName)
}

func acquireAdvisoryLockWith(ctx context.Context, ex lockExecer, dialectName, lockName string) (func() error, error) {
	if lockName == "" {
		lockName = "bourbon_migrations"
	}
	if ex == nil {
		return acquireLocalLock(lockName), nil
	}

	switch dialectName {
	case "postgres", "pgx":
		h := fnv.New64a()
		_, _ = h.Write([]byte(lockName))
		key := int64(h.Sum64())
		if _, err := ex.ExecContextOrExec(ctx, "SELECT pg_advisory_lock($1)", key); err != nil {
			return nil, fmt.Errorf("migrator: acquire postgres advisory lock: %w", err)
		}
		return func() error {
			_, err := ex.ExecContextOrExec(context.Background(), "SELECT pg_advisory_unlock($1)", key)
			return err
		}, nil
	case "mysql":
		acquired, err := ex.QueryRowInt(ctx, "SELECT GET_LOCK(?, 30)", lockName)
		if err != nil {
			return nil, fmt.Errorf("migrator: acquire mysql advisory lock: %w", err)
		}
		if acquired != 1 {
			return nil, fmt.Errorf("migrator: timed out waiting for mysql advisory lock %q", lockName)
		}
		return func() error {
			_, err := ex.ExecContextOrExec(context.Background(), "SELECT RELEASE_LOCK(?)", lockName)
			return err
		}, nil
	default:
		return acquireLocalLock(lockName), nil
	}
}

func acquireLocalLock(lockName string) func() error {
	val, _ := localMigrationLocks.LoadOrStore(lockName, &sync.Mutex{})
	mu := val.(*sync.Mutex)
	mu.Lock()
	return func() error {
		mu.Unlock()
		return nil
	}
}
