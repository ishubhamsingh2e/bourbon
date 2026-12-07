// Package database provides the core database port, transaction management, and connection routing contracts.
package database

import (
	"context"
	"database/sql"
	"errors"
)

var (
	// ErrNotFound is returned when a requested database record does not exist.
	ErrNotFound = errors.New("database: record not found")
	// ErrTxClosed is returned when an operation is attempted on a committed or rolled-back transaction.
	ErrTxClosed = errors.New("database: transaction already committed or rolled back")
	// ErrConnectionNotFound is returned when a requested named connection does not exist.
	ErrConnectionNotFound = errors.New("database: named connection not found")
	// ErrConflict is returned when a unique or exclusion constraint is violated.
	ErrConflict = errors.New("database: conflict / unique constraint violation")
	// ErrForeignKey is returned when a foreign key constraint fails.
	ErrForeignKey = errors.New("database: foreign key constraint violation")
	// ErrDeadlock is returned when the database reports a deadlock or serialization failure.
	ErrDeadlock = errors.New("database: deadlock or serialization failure")
	// ErrTimeout is returned when a database operation exceeds its context deadline.
	ErrTimeout = errors.New("database: query timeout")
	// ErrMaxRowsExceeded is returned when a query exceeds a configured row limit.
	ErrMaxRowsExceeded = errors.New("database: maximum row limit exceeded")
)

// DB represents a pluggable database connection pool.
type DB interface {
	Ping(ctx context.Context) error
	Close() error
	Exec(ctx context.Context, query string, args ...any) (sql.Result, error)
	Query(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRow(ctx context.Context, query string, args ...any) *sql.Row
	BeginTx(ctx context.Context, opts *sql.TxOptions) (Tx, error)
	Replica() DB
	Connection(name string) (DB, error)
}

// Tx represents an active database transaction.
type Tx interface {
	Exec(ctx context.Context, query string, args ...any) (sql.Result, error)
	Query(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRow(ctx context.Context, query string, args ...any) *sql.Row
	Commit() error
	Rollback() error
}

// Driver represents a database connection provider capable of opening a DB instance.
type Driver interface {
	Open() (DB, error)
}
